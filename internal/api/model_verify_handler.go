package api

import (
	"encoding/json"
	"fmt"
	"image"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/evaluation"
	"github.com/DavidSche/raven-go/internal/simulation"
	"github.com/DavidSche/raven-go/pkg/logger"
)

const (
	verifyMaxZipSize   = 200 * 1024 * 1024 // 200MB
	verifyDefaultConf  = 0.05              // mAP 评估默认低置信度阈值（捕获更多检测以构建 PR 曲线）
	verifyDefaultIoU   = 0.5
	verifyDefaultLimit = 200
)

// ModelVerifyHandler 模型精度验证 API Handler（P1-6）。
//
// 对应代码审查报告 §6.4：ONNX 模型精度验证框架。
// 复用仿真服务的 Predict 路径进行推理（与生产解耦），在标注数据集上计算 mAP / precision / recall / F1，
// 并支持与参考指标（如 PyTorch 原模型预计算结果）对齐比对。
type ModelVerifyHandler struct {
	simulationSvc *simulation.Service
	evaluator     *evaluation.Evaluator
	log           *zap.SugaredLogger
}

// NewModelVerifyHandler 创建模型验证 Handler。
func NewModelVerifyHandler(simulationSvc *simulation.Service) *ModelVerifyHandler {
	return &ModelVerifyHandler{
		simulationSvc: simulationSvc,
		evaluator:     evaluation.NewEvaluator(),
		log:           logger.With(zap.String("component", "model_verify_handler")),
	}
}

// Verify POST /api/v1/models/:key/verify
//
// 在标注数据集上验证模型精度。
//
// 请求体为 multipart/form-data：
//   - dataset_zip:        YOLO 格式数据集 ZIP（images/ + labels/ + 可选 classes.txt）
//   - iou_threshold:      （可选）匹配 IoU 阈值，默认 0.5
//   - conf_threshold:     （可选）推理置信度阈值，默认 0.05（mAP 评估建议低阈值）
//   - max_images:         （可选）最大评估图像数，默认 200
//   - include_per_image:  （可选）是否返回逐图结果，默认 false
//   - reference_metrics:  （可选）JSON，参考指标（如 PyTorch 原模型），用于对齐比对
//
// 响应：evaluation.Report
//
// @Summary Verify model accuracy on a labeled dataset
// @Tags models
// @Accept multipart/form-data
// @Produce json
// @Param key path string true "Model key"
// @Param dataset_zip formData file true "YOLO format dataset ZIP"
// @Param iou_threshold formData number false "IoU threshold (default 0.5)"
// @Param conf_threshold formData number false "Confidence threshold (default 0.05)"
// @Param max_images formData int false "Max images (default 200)"
// @Param reference_metrics formData string false "Reference metrics JSON for alignment"
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/models/{key}/verify [post]
func (h *ModelVerifyHandler) Verify(c *gin.Context) {
	if h.simulationSvc == nil {
		RespondError(c, http.StatusServiceUnavailable, "SIMULATION_UNAVAILABLE",
			"simulation service is not initialized")
		return
	}

	modelKey := c.Param("key")
	if modelKey == "" {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "model key is required")
		return
	}

	// 校验模型是否注册
	if _, err := h.simulationSvc.InferenceMgr().GetModelConfig(modelKey); err != nil {
		RespondError(c, http.StatusNotFound, "MODEL_NOT_FOUND",
			fmt.Sprintf("model %s not found: %v", modelKey, err))
		return
	}

	// 读取数据集 ZIP
	file, header, err := c.Request.FormFile("dataset_zip")
	if err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "missing dataset_zip field: "+err.Error())
		return
	}
	defer file.Close()

	if header.Size > verifyMaxZipSize {
		RespondError(c, http.StatusBadRequest, "FILE_TOO_LARGE",
			fmt.Sprintf("dataset zip exceeds %dMB limit", verifyMaxZipSize/(1024*1024)))
		return
	}

	// 保存到临时文件（zip.OpenReader 需要文件路径）
	tmpPath := filepath.Join(os.TempDir(), fmt.Sprintf("eval_dataset_%d.zip", time.Now().UnixMilli()))
	defer os.Remove(tmpPath)

	dst, err := os.Create(tmpPath)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "CREATE_TMP_FAILED", err.Error())
		return
	}
	if _, err := io.Copy(dst, file); err != nil {
		dst.Close()
		RespondError(c, http.StatusInternalServerError, "SAVE_TMP_FAILED", err.Error())
		return
	}
	dst.Close()

	// 解析选项
	opts := parseVerifyOptions(c)

	// 加载数据集
	ds, err := evaluation.LoadDatasetFromZip(tmpPath, opts.MaxImages)
	if err != nil {
		RespondError(c, http.StatusBadRequest, "DATASET_LOAD_FAILED", err.Error())
		return
	}

	// 解析参考指标（可选）
	var ref *evaluation.ReferenceMetrics
	if refJSON := c.PostForm("reference_metrics"); refJSON != "" {
		ref = &evaluation.ReferenceMetrics{}
		if err := json.Unmarshal([]byte(refJSON), ref); err != nil {
			RespondError(c, http.StatusBadRequest, "INVALID_REFERENCE_METRICS",
				fmt.Sprintf("failed to parse reference_metrics: %v", err))
			return
		}
	}

	// 构建推理函数（适配仿真服务 Predict → evaluation.Detection）
	confThreshold := float32(verifyDefaultConf)
	if v, err := strconv.ParseFloat(c.PostForm("conf_threshold"), 32); err == nil && v > 0 {
		confThreshold = float32(v)
	}

	inferFunc := func(img image.Image) ([]evaluation.Detection, error) {
		// 使用低置信度阈值捕获更多检测（mAP 评估需要构建完整 PR 曲线）
		override := simulation.SimulationConfig{
			Postprocess: simulation.PostprocessConfig{
				ConfThreshold: confThreshold,
			},
		}
		result, err := h.simulationSvc.Predict(img, modelKey, override)
		if err != nil {
			return nil, err
		}

		dets := make([]evaluation.Detection, 0, len(result.Detections))
		for _, d := range result.Detections {
			dets = append(dets, evaluation.Detection{
				ClassID: d.ClassID,
				Score:   float64(d.Score),
				Box: evaluation.Box{
					X1: float64(d.X1), Y1: float64(d.Y1),
					X2: float64(d.X2), Y2: float64(d.Y2),
				},
			})
		}
		return dets, nil
	}

	// 执行评估
	report, err := h.evaluator.Evaluate(modelKey, inferFunc, ds, opts, ref)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "EVALUATION_FAILED", err.Error())
		return
	}

	RespondOK(c, report)
}

// parseVerifyOptions 从请求中解析评估选项。
func parseVerifyOptions(c *gin.Context) evaluation.EvalOptions {
	opts := evaluation.EvalOptions{
		IoUThreshold:    verifyDefaultIoU,
		MaxImages:       verifyDefaultLimit,
		IncludePerImage: false,
	}

	if v, err := strconv.ParseFloat(c.PostForm("iou_threshold"), 64); err == nil && v > 0 && v < 1 {
		opts.IoUThreshold = v
	}
	if v, err := strconv.Atoi(c.PostForm("max_images")); err == nil && v > 0 {
		opts.MaxImages = v
	}
	if v := c.PostForm("include_per_image"); v == "true" || v == "1" {
		opts.IncludePerImage = true
	}

	return opts
}
