package core

// Stage name constants — all stage names must be defined here.
// New stages should add their constant here and register via RegisterStageFactory.

const (
	StageTracker            = "tracker"
	StageRuleEngine         = "rule_engine"
	StageFilter             = "filter"
	StageMotionCompensation = "motion_compensation"
	StageOverlay            = "overlay"
	StageBroadcast          = "broadcast"
	StageSegmentation       = "segmentation"
	StageOCR                = "ocr"
	StagePose               = "pose"
	StageROIFetch           = "roi_fetch"
	StageROIResultPublish   = "roi_result_publish"
	StageDepth              = "depth"
	StageProximity          = "proximity"

	// 新增 Stage — v4 Pipeline Metadata System
	StageSpeedEstimator   = "speed_estimator"
	StageMaskAnalyzer     = "mask_analyzer"
	StageHomography       = "homography"
	StageLaneDetect       = "lane_detect"
	StageDistanceEstimate = "distance_estimate"
	StageClassCounter     = "class_counter"
	StageDensityEstimator = "density_estimator"
	StageHeatmap          = "heatmap"

	// v6.1 新增 — Phase 1 P0
	StageDwellTime        = "dwell_time"        // 独立驻留时间 Stage（AI_Smart_Store_Analytics）
	StageCollisionWarning = "collision_warning" // 碰撞预警 Stage（ADAS）
)
