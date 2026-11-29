package server

import (
	"math"
	"strings"
	"testing"

	"github.com/8thlight-daveloper/landline/internal/model"
)

func TestTheSmallestPossibleClockDifferenceIsWrittenAsAPositiveNumberOfSecondsBehind(t *testing.T) {
	reason := clockReason(&model.ClockSkewError{Seconds: math.MinInt64})
	if strings.Contains(reason.text, "-") || !strings.Contains(reason.text, "seconds behind") {
		t.Errorf("got %q, want a non-negative number of seconds behind", reason.text)
	}
}
