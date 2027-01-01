package utils

// Volume is the kind of place that holds a file.
type Volume string

const (
	VolumeLocal     Volume = "local"
	VolumeRemovable Volume = "removable"
	VolumeNetwork   Volume = "network" // another computer
	VolumeUnknown   Volume = "unknown"
)
