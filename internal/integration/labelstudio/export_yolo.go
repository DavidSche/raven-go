package labelstudio

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// exportedItem 记录已导出的文件信息，用于 train/val 划分
type exportedItem struct {
	baseName string
	hasLabel bool
}

// runExportYOLO 下载图片+标注，生成 YOLO 格式数据集并打包为 zip
func (d *LabelStudioDriver) runExportYOLO(ctx context.Context, h *exportHandle) {
	client := NewClient(d)
	h.setStatus(LSAnnotateRunning)

	// 1. 获取项目标签映射
	labelMap, err := client.GetProjectLabels(ctx, h.req.ProjectID)
	if err != nil {
		h.setError(fmt.Sprintf("get project labels: %v", err))
		return
	}
	if len(labelMap) == 0 {
		h.setError("no labels found in project label_config")
		return
	}

	// 2. 拉取全部任务
	tasks, err := client.ListAllTasks(ctx, h.req.ProjectID)
	if err != nil {
		h.setError(fmt.Sprintf("list tasks: %v", err))
		return
	}
	h.setTotal(len(tasks))
	if len(tasks) == 0 {
		h.setError("no tasks to export")
		return
	}

	// 3. 创建输出目录（忽略用户传入的 OutputDir，强制使用 exportRootDir 防止路径遍历）
	outputDir := filepath.Join(d.exportRootDir, fmt.Sprintf("ls_%d_%s", h.req.ProjectID, h.handle.ID))
	imagesDir := filepath.Join(outputDir, "images")
	labelsDir := filepath.Join(outputDir, "labels")
	if err := os.MkdirAll(imagesDir, 0o755); err != nil {
		h.setError(fmt.Sprintf("create images dir: %v", err))
		return
	}
	if err := os.MkdirAll(labelsDir, 0o755); err != nil {
		h.setError(fmt.Sprintf("create labels dir: %v", err))
		return
	}

	// 4. 逐任务下载图片 + 生成 label txt
	items := make([]exportedItem, 0, len(tasks))
	var errCount int

	for _, task := range tasks {
		if ctx.Err() != nil {
			h.setStatus(LSAnnotateCancelled)
			return
		}

		imageURL, _ := task.Data["image"].(string)
		if imageURL == "" {
			errCount++
			d.log.Warnw("ls export yolo: task has no image", "taskID", task.ID)
			h.addProgress()
			continue
		}

		// 下载图片
		imgBytes, ext, err := d.downloadImageRaw(ctx, imageURL)
		if err != nil {
			errCount++
			d.log.Warnw("ls export yolo: download image failed", "taskID", task.ID, "error", err)
			h.addProgress()
			continue
		}

		baseName := fmt.Sprintf("%d", task.ID)
		imgPath := filepath.Join(imagesDir, baseName+ext)
		if err := os.WriteFile(imgPath, imgBytes, 0o644); err != nil {
			errCount++
			d.log.Warnw("ls export yolo: write image failed", "taskID", task.ID, "error", err)
			h.addProgress()
			continue
		}

		// 生成 YOLO label 文件
		labelLines := d.taskToYOLO(task, labelMap)
		labelPath := filepath.Join(labelsDir, baseName+".txt")
		labelContent := strings.Join(labelLines, "\n")
		if labelContent != "" {
			labelContent += "\n"
		}
		if err := os.WriteFile(labelPath, []byte(labelContent), 0o644); err != nil {
			errCount++
			d.log.Warnw("ls export yolo: write label failed", "taskID", task.ID, "error", err)
			h.addProgress()
			continue
		}

		items = append(items, exportedItem{baseName: baseName, hasLabel: len(labelLines) > 0})
		h.addProgress()
	}

	// 5. 划分 train/val
	trainSplit := h.req.TrainSplit
	if trainSplit <= 0 || trainSplit >= 1 {
		trainSplit = 0.8
	}
	d.splitDataset(outputDir, items, trainSplit)

	// 6. 写 dataset.yaml
	if err := d.writeDatasetYAML(outputDir, labelMap); err != nil {
		d.log.Warnw("ls export yolo: write dataset.yaml failed", "error", err)
	}

	// 7. 打包 zip
	zipPath := outputDir + ".zip"
	if err := zipDirectory(outputDir, zipPath); err != nil {
		h.setError(fmt.Sprintf("zip dataset: %v", err))
		os.RemoveAll(outputDir)
		return
	}

	h.setOutputPath(zipPath)
	h.setStatus(LSAnnotateCompleted)
	d.log.Infow("ls yolo export completed", "handleId", h.handle.ID, "outputPath", zipPath, "total", len(tasks), "errors", errCount)
}

// downloadImageRaw 下载图片原始字节，返回内容和扩展名
func (d *LabelStudioDriver) downloadImageRaw(ctx context.Context, url string) ([]byte, string, error) {
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		url = strings.TrimRight(d.lsURL, "/") + "/" + strings.TrimLeft(url, "/")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	if err := d.setAuthHeader(req); err != nil {
		return nil, "", fmt.Errorf("set auth: %w", err)
	}

	resp, err := d.httpClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("download image status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxImageSize))
	if err != nil {
		return nil, "", err
	}

	ext := imageExtensionFromContentType(resp.Header.Get("Content-Type"), url)
	return body, ext, nil
}

// imageExtensionFromContentType 从 Content-Type 或 URL 推断图片扩展名
func imageExtensionFromContentType(contentType, url string) string {
	switch strings.ToLower(contentType) {
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	case "image/bmp":
		return ".bmp"
	}
	lower := strings.ToLower(url)
	for _, e := range []string{".jpg", ".jpeg", ".png", ".webp", ".gif", ".bmp"} {
		if strings.HasSuffix(lower, e) {
			if e == ".jpeg" {
				return ".jpg"
			}
			return e
		}
	}
	return ".jpg"
}

// taskToYOLO 将任务的标注转换为 YOLO 格式行（class cx cy w h，0-1 归一化）
// 仅处理 rectanglelabels 类型；其他类型（brush/polygon/keypoint）提取外接矩形
func (d *LabelStudioDriver) taskToYOLO(task LSTask, labelMap map[string]int) []string {
	var lines []string
	for _, ann := range task.Annotations {
		for _, rawResult := range ann.Result {
			m, ok := rawResult.(map[string]any)
			if !ok {
				continue
			}
			resultType, _ := m["type"].(string)
			value, ok := m["value"].(map[string]any)
			if !ok {
				continue
			}

			x, y, w, h, labels := extractBoxAndLabels(resultType, value)
			if w <= 0 || h <= 0 || len(labels) == 0 {
				continue
			}

			for _, label := range labels {
				classID, ok := labelMap[label]
				if !ok {
					continue
				}
				cx := (x + w/2) / 100.0
				cy := (y + h/2) / 100.0
				nw := w / 100.0
				nh := h / 100.0
				lines = append(lines, fmt.Sprintf("%d %.6f %.6f %.6f %.6f", classID, cx, cy, nw, nh))
			}
		}
	}
	return lines
}

// extractBoxAndLabels 从 LS result value 中提取 bbox 和标签列表
// 支持 rectanglelabels / brushlabels / polygonlabels / keypointlabels
func extractBoxAndLabels(resultType string, value map[string]any) (x, y, w, h float64, labels []string) {
	switch resultType {
	case "rectanglelabels":
		x = toFloat(value["x"])
		y = toFloat(value["y"])
		w = toFloat(value["width"])
		h = toFloat(value["height"])
		labels = toStringSlice(value["rectanglelabels"])
	case "brushlabels":
		// brushlabels 无 bbox，需从 original_width/height 和 rle 推断（简化：跳过）
		return 0, 0, 0, 0, nil
	case "polygonlabels":
		x = toFloat(value["x"])
		y = toFloat(value["y"])
		w = toFloat(value["width"])
		h = toFloat(value["height"])
		labels = toStringSlice(value["polygonlabels"])
	case "keypointlabels":
		x = toFloat(value["x"])
		y = toFloat(value["y"])
		w = toFloat(value["width"])
		h = toFloat(value["height"])
		labels = toStringSlice(value["keypointlabels"])
	}
	return
}

func toFloat(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case float32:
		return float64(t)
	case int:
		return float64(t)
	case int64:
		return float64(t)
	}
	return 0
}

func toStringSlice(v any) []string {
	switch t := v.(type) {
	case []any:
		result := make([]string, 0, len(t))
		for _, item := range t {
			if s, ok := item.(string); ok {
				result = append(result, s)
			}
		}
		return result
	case []string:
		return t
	}
	return nil
}

// splitDataset 将 images/ 和 labels/ 中的文件按 trainSplit 比例划分为 train/val
func (d *LabelStudioDriver) splitDataset(outputDir string, items []exportedItem, trainSplit float64) {
	if len(items) == 0 {
		return
	}

	trainImgDir := filepath.Join(outputDir, "images", "train")
	valImgDir := filepath.Join(outputDir, "images", "val")
	trainLblDir := filepath.Join(outputDir, "labels", "train")
	valLblDir := filepath.Join(outputDir, "labels", "val")
	_ = os.MkdirAll(trainImgDir, 0o755)
	_ = os.MkdirAll(valImgDir, 0o755)
	_ = os.MkdirAll(trainLblDir, 0o755)
	_ = os.MkdirAll(valLblDir, 0o755)

	rng := rand.New(rand.NewSource(42))
	perm := rng.Perm(len(items))
	trainCount := int(float64(len(items)) * trainSplit)

	imagesDir := filepath.Join(outputDir, "images")
	labelsDir := filepath.Join(outputDir, "labels")

	// 一次性读取 images 目录，构建 baseName→fileName 映射
	entries, err := os.ReadDir(imagesDir)
	if err != nil {
		d.log.Warnw("splitDataset: read images dir failed", "error", err)
		return
	}
	fileMap := make(map[string]string, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		dot := strings.LastIndex(name, ".")
		if dot > 0 {
			fileMap[name[:dot]] = name
		}
	}

	for i, idx := range perm {
		item := items[idx]
		fileName, ok := fileMap[item.baseName]
		if !ok {
			continue
		}

		srcImg := filepath.Join(imagesDir, fileName)
		srcLbl := filepath.Join(labelsDir, item.baseName+".txt")

		var dstImg, dstLbl string
		if i < trainCount {
			dstImg = filepath.Join(trainImgDir, fileName)
			dstLbl = filepath.Join(trainLblDir, item.baseName+".txt")
		} else {
			dstImg = filepath.Join(valImgDir, fileName)
			dstLbl = filepath.Join(valLblDir, item.baseName+".txt")
		}
		if err := os.Rename(srcImg, dstImg); err != nil {
			d.log.Warnw("splitDataset: rename image failed", "src", srcImg, "dst", dstImg, "error", err)
		}
		if err := os.Rename(srcLbl, dstLbl); err != nil {
			d.log.Warnw("splitDataset: rename label failed", "src", srcLbl, "dst", dstLbl, "error", err)
		}
	}
}

// writeDatasetYAML 写 YOLO dataset.yaml 文件
func (d *LabelStudioDriver) writeDatasetYAML(outputDir string, labelMap map[string]int) error {
	yamlPath := filepath.Join(outputDir, "dataset.yaml")

	labels := make([]string, len(labelMap))
	for name, idx := range labelMap {
		if idx < len(labels) {
			labels[idx] = name
		}
	}

	var sb strings.Builder
	sb.WriteString("path: .\n")
	sb.WriteString("train: images/train\n")
	sb.WriteString("val: images/val\n")
	sb.WriteString(fmt.Sprintf("nc: %d\n", len(labels)))
	sb.WriteString("names:\n")
	for i, name := range labels {
		sb.WriteString(fmt.Sprintf("  %d: %s\n", i, name))
	}

	return os.WriteFile(yamlPath, []byte(sb.String()), 0o644)
}

// buildExportPath 构建导出文件路径
func (d *LabelStudioDriver) buildExportPath(projectID int, handleID, ext string) string {
	return filepath.Join(d.exportRootDir, fmt.Sprintf("ls_%d_%s.%s", projectID, handleID, ext))
}

// zipDirectory 将目录打包为 zip
func zipDirectory(srcDir, zipPath string) error {
	if err := os.MkdirAll(filepath.Dir(zipPath), 0o755); err != nil {
		return err
	}

	zipFile, err := os.Create(zipPath)
	if err != nil {
		return err
	}
	defer zipFile.Close()

	w := zip.NewWriter(zipFile)
	defer w.Close()

	return filepath.Walk(srcDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}

		relPath, err := filepath.Rel(filepath.Dir(srcDir), path)
		if err != nil {
			return err
		}
		relPath = filepath.ToSlash(relPath)

		writer, err := w.Create(relPath)
		if err != nil {
			return err
		}

		reader, err := os.Open(path)
		if err != nil {
			return err
		}

		_, copyErr := io.Copy(writer, reader)
		closeErr := reader.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
}
