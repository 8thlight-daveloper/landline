package session

import "fmt"

const (
	notificationTitle     = "Landline"
	reasonClock           = "clock"
	reasonRefused         = "refused"
	clockPollsToShow      = 2
	refusedMachineKeyBody = "The switchboard refuses this Mac's machine key. Its log on the switchboard's machine says why. If this Mac was revoked, join again with a new invite code."
)

type Notification struct {
	Title string
	Body  string
}

type Notifier interface {
	Show(Notification)
}

type Notices struct {
	address         string
	credential      string
	clockPolls      int
	clockNotified   bool
	refusedNotified bool
}

func (n Notices) Poll(observed Observed) (Notices, []Notification) {
	if observed.Address != n.address || observed.Credential != n.credential {
		n = Notices{address: observed.Address, credential: observed.Credential}
	}
	if observed.Reachable {
		n.clockNotified, n.refusedNotified = false, false
	}
	if observed.RefusalReason != reasonClock {
		n.clockPolls = 0
	}
	switch observed.RefusalReason {
	case reasonRefused:
		if !n.refusedNotified {
			n.refusedNotified = true
			return n, []Notification{{Title: notificationTitle, Body: refusedMachineKeyBody}}
		}
	case reasonClock:
		n.clockPolls++
		if n.clockPolls >= clockPollsToShow && !n.clockNotified {
			n.clockNotified = true
			return n, []Notification{{Title: notificationTitle, Body: clockBody(observed.ClockDifference)}}
		}
	}
	return n, nil
}

func clockBody(difference int64) string {
	seconds, direction := uint64(difference), "ahead of"
	if difference < 0 {
		seconds, direction = uint64(-difference), "behind"
	}
	return fmt.Sprintf("This Mac's clock is %d seconds %s the switchboard's, so the switchboard refuses its machine key. Set the clock.", seconds, direction)
}
