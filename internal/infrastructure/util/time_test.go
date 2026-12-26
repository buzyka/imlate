package util

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInAppLocal_FollowsDaylightSavingTime(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)
	SetAppLocal(berlin)
	t.Cleanup(func() { SetAppLocal(time.Local) })

	winter := time.Date(2026, 12, 1, 8, 30, 0, 0, time.UTC)
	summer := time.Date(2026, 7, 1, 7, 30, 0, 0, time.UTC)

	assert.Equal(t, "09:30", InAppLocal(winter).Format("15:04"))
	assert.Equal(t, "09:30", InAppLocal(summer).Format("15:04"))
	assert.True(t, InAppLocal(winter).Equal(winter))
}
