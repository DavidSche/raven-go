package core

// DataKey — StageData 键的类型化字符串，编译期安全
// 所有 Stage 的 inputs/outputs 必须使用这些常量，避免命名漂移
// 新增 Key 需在此文件统一注册
type DataKey string

const (
	// 原始帧
	DataFrame DataKey = "frame"

	// 检测与跟踪
	DataDetections DataKey = "detections"
	DataTracks     DataKey = "tracks"
	DataMasks      DataKey = "masks"
	DataKeypoints  DataKey = "keypoints"

	// 深度与距离
	DataDepth    DataKey = "depth"
	DataDistance DataKey = "distance"

	// 速度与运动
	DataSpeed DataKey = "speed"

	// 车道与位置
	DataLaneDeparture  DataKey = "lane_departure"
	DataWorldPositions DataKey = "world_positions"

	// 分析指标
	DataMaskMetrics DataKey = "mask_metrics"
	DataProximity   DataKey = "proximity"
	DataClassCounts DataKey = "class_counts"
	DataDensity     DataKey = "density"
	DataHeatmap     DataKey = "heatmap"

	// OCR 识别结果
	DataOCRResult DataKey = "ocr_result"

	// v6.1 新增 — Phase 1 P0
	DataDwellTime        DataKey = "dwell_time"        // 驻留时间（trackID → 秒）
	DataCollisionWarning DataKey = "collision_warning" // 碰撞预警（TTC + 距离）
	DataFallEvents       DataKey = "fall_events"       // 摔倒事件（基于 pose）
	DataClassification   DataKey = "classification"    // CNN 分类结果（非 YOLO）
)
