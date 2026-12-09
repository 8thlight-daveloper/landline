package selectionquery

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
)

const (
	ExitSelected    = 0
	ExitError       = 1
	ExitUsage       = 2
	ExitNone        = 3
	ExitNotFresh    = 4
	ExitNoNavigator = 5

	MaxReply = 64 << 10
)

var (
	idPattern     = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)
	knownStatuses = map[string]bool{"selected": true, "none": true, "gone": true, "changed": true, "stale": true}
)

type Outcome struct {
	Exit   int
	Stdout string
	Reason string
}

func failure(reason string, args ...any) Outcome {
	return Outcome{Exit: ExitError, Reason: "landline: " + fmt.Sprintf(reason, args...)}
}

func Interpret(data []byte, instance string, asJSON bool) Outcome {
	if len(data) > MaxReply {
		return failure("the navigator's reply is longer than %d bytes", MaxReply)
	}
	if len(data) == 0 {
		return failure("the navigator closed the connection with no reply")
	}
	if data[len(data)-1] != '\n' || bytes.Count(data, []byte("\n")) != 1 {
		return failure("the navigator's reply is not one line that ends with a newline")
	}
	var reply map[string]any
	if err := json.Unmarshal(data, &reply); err != nil {
		return failure("the navigator's reply is not a JSON object")
	}
	status, _ := reply["status"].(string)
	if !knownStatuses[status] {
		return failure("the navigator's reply has no known status")
	}
	if named, _ := reply["instance"].(string); named != instance {
		return failure("the navigator's reply is for another instance")
	}
	id, problem := agentID(reply, status)
	if problem != "" {
		return failure("%s", problem)
	}
	return answer(status, id, string(data), asJSON)
}

func agentID(reply map[string]any, status string) (string, string) {
	raw, present := reply["id"]
	if !present {
		if status == "none" {
			return "", ""
		}
		return "", "the navigator's reply names no agent"
	}
	id, isText := raw.(string)
	if !isText || !idPattern.MatchString(id) {
		return "", "the navigator's reply holds an agent id that the delivery protocol does not allow"
	}
	return id, ""
}

func answer(status, id, line string, asJSON bool) Outcome {
	outcome := Outcome{}
	if asJSON {
		outcome.Stdout = line
	}
	switch status {
	case "selected":
		outcome.Exit = ExitSelected
		if !asJSON {
			outcome.Stdout = id + "\n"
		}
	case "none":
		outcome.Exit, outcome.Reason = ExitNone, "landline: nothing is selected"
	case "gone":
		outcome.Exit, outcome.Reason = ExitNotFresh, fmt.Sprintf("landline: the selected agent %s is gone. Move the selection in the navigator", id)
	case "changed":
		outcome.Exit, outcome.Reason = ExitNotFresh, fmt.Sprintf("landline: the selected agent %s changed. Move the selection in the navigator", id)
	default:
		outcome.Exit, outcome.Reason = ExitNotFresh, fmt.Sprintf("landline: the selection of %s is stale. The navigator has no fresh list of agents", id)
	}
	return outcome
}
