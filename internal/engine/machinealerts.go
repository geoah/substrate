package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// alertKeyMachine prefixes the key of the alert of a machine that is away; the
// id of its llm/environmentprovider record follows it.
const alertKeyMachine = "machine.away/"

// awayTooLong is since when a machine that is in use has been away for longer
// than its owner should have to find out alone, zero for any other. One that
// never connected is still being set up.
func (m *machineLinks) awayTooLong(row *erow, now time.Time) time.Time {
	if !isMachine(row) || row.Props["enabled"] != true || propString(row, "lastSeen") == "" {
		return time.Time{}
	}
	worker := m.worker(row.ID)
	if worker == nil {
		return time.Time{}
	}
	// By this server's own watch: while it was down itself, no machine was
	// away.
	link, away := worker.current()
	if link != nil || away.IsZero() || now.Sub(away) < m.times.alert {
		return time.Time{}
	}
	return away
}

// machineAlertDue is the write a machine's alert needs, as connectionAlertDue
// is for a connection's: one that the owner resolved stays so until the machine
// was back.
func (m *machineLinks) machineAlertDue(row, alert *erow, now time.Time) (raise *alertRaise, clears bool) {
	known := false
	if alert != nil && alert.DeletedAt == nil {
		n, _ := alertCount(alert.Props["count"])
		known = n > 0
	}
	since := m.awayTooLong(row, now)
	if since.IsZero() {
		if !known || !isMachine(row) || row.Props["enabled"] != true {
			return nil, known
		}
		// A server that has just started has not waited for it yet.
		worker := m.worker(row.ID)
		if worker == nil {
			return nil, false
		}
		link, _ := worker.current()
		return nil, link != nil
	}
	if known {
		return nil, false
	}
	return &alertRaise{
		key:     alertKeyMachine + row.ID,
		level:   alertLevelError,
		summary: fmt.Sprintf("Machine %q is not connected", cmp.Or(propString(row, "label"), row.ID)),
		detail: strings.TrimSpace(fmt.Sprintf("%s\n\nIts environments cannot be used since %s. Check that the machine is on and that Substrate's agent runs there, or pause it under Sandboxes.",
			propString(row, "statusDetail"), since.UTC().Format("2006-01-02 at 15:04 UTC"))),
		about: []string{vocabulary.RecordPath(row.Kind, row.ID)},
		count: 1,
		since: since,
	}, false
}

func (m *machineLinks) settleAlerts(ctx context.Context) error {
	rows, err := m.ds.liveRowsOf(ctx, vocabulary.KindLLMEnvironmentProvider)
	if err != nil {
		return err
	}
	open, err := openAlerts(ctx, m.ds.db, alertKeyMachine)
	if err != nil {
		return err
	}
	machines := map[string]*erow{}
	for id := range open {
		machines[id] = nil
	}
	for _, row := range rows {
		if isMachine(row) || machines[row.ID] == nil {
			machines[row.ID] = row
		}
	}
	var errs []error
	for id, row := range machines {
		if err := m.settleAlert(ctx, id, row); err != nil {
			errs = append(errs, fmt.Errorf("machine %s: %w", id, err))
		}
	}
	return errors.Join(errs...)
}

// settleAlert decides on row, nil for a machine that is gone, before it takes
// the changelog lock, and again on what it reads under it.
func (m *machineLinks) settleAlert(ctx context.Context, id string, row *erow) error {
	ref := eref{Kind: kindAlert, ID: alertID(alertKeyMachine + id)}
	alert, err := m.ds.loadRowDB(ctx, ref)
	if err != nil {
		return err
	}
	if raise, clears := m.machineAlertDue(row, alert, nowUTC()); raise == nil && !clears {
		return nil
	}
	return m.ds.inTx(ctx, substrate.ActorSystem, true, func(t *txn) error {
		row, err := t.loadRow(eref{Kind: vocabulary.KindLLMEnvironmentProvider, ID: id}, false)
		if err != nil {
			return err
		}
		alert, err := t.loadRow(ref, false)
		if err != nil {
			return err
		}
		raise, clears := m.machineAlertDue(row, alert, t.now)
		switch {
		case raise != nil:
			return t.raiseAlert(substrate.ActorSystem, *raise)
		case clears:
			return t.writeAlert(substrate.ActorSystem, ref.ID, map[string]any{"state": alertStateResolved, "count": 0})
		}
		return nil
	})
}
