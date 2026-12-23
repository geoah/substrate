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

// alertKeyConnection prefixes the key of a connection's failing alert; the id
// of its llm/mcpserver record follows it.
const alertKeyConnection = "connection.failing/"

// connectionFault is the alert that a connection calls for once it has worked:
// it needs its sign-in again, or it has failed for the failing window past the
// refresh that was due. One still being set up, and one switched off, calls
// for none.
func (ds *dataset) connectionFault(row *erow, now time.Time) *alertRaise {
	if row == nil || row.DeletedAt != nil || !mcpServerEnabled(row) {
		return nil
	}
	read, err := time.Parse(time.RFC3339Nano, propString(row, "discoveredAt"))
	if err != nil {
		return nil
	}
	problem, remedy, since := "needs its sign-in again", "Connect it again", row.UpdatedAt
	switch propString(row, "status") {
	case mcpStatusAuthorizing:
	case mcpStatusError:
		problem, remedy = "has stopped working", "Check it"
		since = read.Add(time.Duration(mcpRefreshMinutes(row)) * time.Minute)
		if now.Sub(since) < ds.svc.healthFailingAfter {
			return nil
		}
	default:
		return nil
	}
	return &alertRaise{
		key:     alertKeyConnection + row.ID,
		level:   alertLevelError,
		summary: fmt.Sprintf("Connection %q %s", cmp.Or(propString(row, "label"), row.ID), problem),
		detail: strings.TrimSpace(fmt.Sprintf("%s\n\n%s under Providers, MCP servers. Its tools were last read on %s.",
			propString(row, "lastError"), remedy, read.UTC().Format("2006-01-02 at 15:04 UTC"))),
		about: []string{vocabulary.RecordPath(row.Kind, row.ID)},
		count: 1,
		since: since,
	}
}

// connectionAlertDue is the write a connection's alert needs: to be raised, to
// be cleared, or neither. The alert's count, not its state, says that the
// engine knows of the problem. So one the owner resolved by hand stays
// resolved until the connection works again or fails in another way.
func (ds *dataset) connectionAlertDue(row, alert *erow, now time.Time) (raise *alertRaise, clears bool) {
	known := false
	if alert != nil && alert.DeletedAt == nil {
		n, _ := alertCount(alert.Props["count"])
		known = n > 0
	}
	fault := ds.connectionFault(row, now)
	if fault != nil && known && alert.Props["summary"] == fault.summary {
		return nil, false
	}
	return fault, fault == nil && known
}

// settleConnectionAlerts raises and clears the failing alerts of the
// repository's live connections, rows, and clears those of connections that
// are gone. It goes by what stands, so a connection that an older server lost
// gets its alert too.
func (ds *dataset) settleConnectionAlerts(ctx context.Context, rows []*erow) error {
	open, err := openAlerts(ctx, ds.db, alertKeyConnection)
	if err != nil {
		return err
	}
	connections := map[string]*erow{}
	for id := range open {
		connections[id] = nil
	}
	for _, row := range rows {
		connections[row.ID] = row
	}
	var errs []error
	for id, row := range connections {
		if err := ds.settleConnectionAlert(ctx, id, row); err != nil {
			errs = append(errs, fmt.Errorf("connection %s: %w", id, err))
		}
	}
	return errors.Join(errs...)
}

// settleConnectionAlert decides on row, nil for a connection that is gone,
// before it takes the changelog lock, and again on what it reads under it.
func (ds *dataset) settleConnectionAlert(ctx context.Context, id string, row *erow) error {
	ref := eref{Kind: kindAlert, ID: alertID(alertKeyConnection + id)}
	alert, err := ds.loadRowDB(ctx, ref)
	if err != nil {
		return err
	}
	if raise, clears := ds.connectionAlertDue(row, alert, nowUTC()); raise == nil && !clears {
		return nil
	}
	return ds.inTx(ctx, substrate.ActorSystem, true, func(t *txn) error {
		row, err := t.loadRow(eref{Kind: vocabulary.KindLLMMCPServer, ID: id}, false)
		if err != nil {
			return err
		}
		alert, err := t.loadRow(ref, false)
		if err != nil {
			return err
		}
		raise, clears := ds.connectionAlertDue(row, alert, t.now)
		switch {
		case raise != nil:
			return t.raiseAlert(substrate.ActorSystem, *raise)
		case clears:
			return t.writeAlert(substrate.ActorSystem, ref.ID, map[string]any{"state": alertStateResolved, "count": 0})
		}
		return nil
	})
}
