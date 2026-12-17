package plugins

import (
	"testing"

	"github.com/robinjoseph08/golib/logger"
	"github.com/stretchr/testify/assert"
)

func TestLogData_FieldsNeverReplaceTheTag(t *testing.T) {
	t.Parallel()
	fields := logger.Data{"plugin": "other", "plugin_scope": "local", "path": "/a.cbr"}
	assert.Equal(t, logger.Data{"plugin": "comic", "plugin_scope": "shisho", "path": "/a.cbr"},
		LogData("shisho", "comic", fields))
	assert.Equal(t, "other", fields["plugin"], "the caller's map is left alone")
}
