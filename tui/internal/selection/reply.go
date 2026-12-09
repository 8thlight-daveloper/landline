package selection

import (
	"time"

	"github.com/8thlight-daveloper/landline/tui/internal/clean"
)

type Reply struct {
	Status     Status  `json:"status"`
	Instance   string  `json:"instance"`
	Filter     *string `json:"filter"`
	Server     string  `json:"server"`
	SnapshotAt string  `json:"snapshot_at,omitempty"`
	Identity   *string `json:"identity,omitempty"`
	ID         *string `json:"id,omitempty"`
	Host       *string `json:"host,omitempty"`
	Harness    *string `json:"harness,omitempty"`
	Project    *string `json:"project,omitempty"`
	State      *string `json:"state,omitempty"`
}

func (t Tracker) Reply(instance, server string, now time.Time) Reply {
	status := t.Status(now)
	reply := Reply{Status: status, Instance: instance, Filter: t.filter, Server: clean.Text(server)}
	if t.haveSnapshot {
		reply.SnapshotAt = t.arrived.UTC().Format(time.RFC3339)
	}
	if status == None {
		return reply
	}
	claim := identityClaim
	row := t.current
	reply.Identity, reply.ID, reply.Host, reply.Harness, reply.Project = &claim, &row.ID, &row.Host, &row.Harness, &row.Project
	if status != Gone {
		reply.State = &row.State
	}
	return reply
}
