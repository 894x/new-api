package constant

import "slices"

var videoResolutions = []string{"360p", "480p", "512p", "540p", "576p", "720p", "768p", "900p", "1024p", "1080p", "1440p", "2k", "4k", "8k", "unspecified"}

func VideoResolutions() []string { return slices.Clone(videoResolutions) }

func ValidVideoResolution(value string) bool { return slices.Contains(videoResolutions, value) }
