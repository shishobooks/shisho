package plugins

import "github.com/robinjoseph08/golib/logger"

// LogData tags a log line with a plugin: its ID under "plugin", which a job
// log keeps in a column of its own for filtering, and its scope under
// "plugin_scope", which tells two plugins with one ID apart. Every line about
// a plugin is tagged this way, in the server log and job logs alike. The
// fields given are added to the new map it returns; they never replace the
// tag.
func LogData(scope, id string, fields ...logger.Data) logger.Data {
	data := logger.Data{}
	for _, f := range fields {
		for k, v := range f {
			data[k] = v
		}
	}
	data["plugin"] = id
	data["plugin_scope"] = scope
	return data
}
