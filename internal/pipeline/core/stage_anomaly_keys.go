package core

// Anomaly pipeline uses a dedicated no-identity overlay/data stage.
const StageAnomalyOverlay = "anomaly_overlay"

// DataAnomaly is the anomaly image/map semantic carrier; it is never an
// object track or object identity.
const DataAnomaly DataKey = "anomaly"
