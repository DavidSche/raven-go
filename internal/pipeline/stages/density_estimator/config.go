package density_estimator

// DensityEstimatorConfig — 密度估算参数
type DensityEstimatorConfig struct {
	GridSize    int     `json:"grid_size" title:"Grid Size" default:"8" minimum:"2" maximum:"64" desc:"Number of grid cells per axis for density calculation"`
	Threshold   float64 `json:"threshold" title:"Density Threshold" default:"0.5" minimum:"0" maximum:"1" desc:"Density ratio threshold for crowding alert (0-1)"`
	TargetClass string  `json:"target_class,omitempty" title:"Target Class" desc:"Only count detections of this class (empty = all classes)"`
	MinConf     float32 `json:"min_conf,omitempty" title:"Min Confidence" default:"0.25" minimum:"0" maximum:"1" desc:"Minimum detection confidence to include"`
}
