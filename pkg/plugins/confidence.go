package plugins

// EffectiveConfidenceThreshold is the threshold a Scan applies to a plugin's
// results: the plugin's own when it has one, otherwise the server's.
func EffectiveConfidenceThreshold(pluginThreshold *float64, serverDefault float64) float64 {
	if pluginThreshold != nil {
		return *pluginThreshold
	}
	return serverDefault
}
