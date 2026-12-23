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

// markFailing adds to a write when the connection stopped working, unless its
// row says so already: now, or when an older server lost its sign-in. One that
// has never worked is still being set up. Only a server that answers, or an
// edit that leads elsewhere, takes the time away again.
func markFailing(row *erow, props map[string]any, now time.Time) {
	if propString(row, "failingSince") != "" || propString(row, "discoveredAt") == "" {
		return
	}
	since := connectionFailingSince(row)
	if since.IsZero() {
		since = now
	}
	props["failingSince"] = since.UTC().Format(time.RFC3339Nano)
}

// connectionFailingSince is when a connection that is in use stopped working,
// zero for any other.
func connectionFailingSince(row *erow) time.Time {
	if row == nil || row.DeletedAt != nil || !mcpServerEnabled(row) {
		return time.Time{}
	}
	if since, err := time.Parse(time.RFC3339Nano, propString(row, "failingSince")); err == nil {
		return since
	}
	// An older server did not note it, and a connection that waits for its
	// sign-in is not tried again.
	if propString(row, "status") == mcpStatusAuthorizing && propString(row, "discoveredAt") != "" {
		return row.UpdatedAt
	}
	return time.Time{}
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
	since := connectionFailingSince(row)
	if since.IsZero() {
		return nil, known
	}
	var problem, remedy string
	switch propString(row, "status") {
	case mcpStatusAuthorizing:
		problem, remedy = "needs its sign-in again", "Connect it again"
	case mcpStatusError:
		// One that the owner knows of as a lost sign-in is not over because a
		// new sign-in met a server that is down.
		if !known && now.Sub(since) < ds.svc.healthFailingAfter {
			return nil, false
		}
		problem, remedy = "has stopped working", "Check it"
	default:
		// It holds a new token or a new sign-in. Whether its server takes
		// that, only the next refresh shows.
		return nil, false
	}
	// Its label may have changed since.
	if known && strings.HasSuffix(propString(alert, "summary"), problem) {
		return nil, false
	}
	return &alertRaise{
		key:     alertKeyConnection + row.ID,
		level:   alertLevelError,
		summary: fmt.Sprintf("Connection %q %s", cmp.Or(propString(row, "label"), row.ID), problem),
		detail: strings.TrimSpace(fmt.Sprintf("%s\n\n%s under Providers, MCP servers. It has been failing since %s.",
			propString(row, "lastError"), remedy, since.UTC().Format("2006-01-02 at 15:04 UTC"))),
		about: []string{vocabulary.RecordPath(row.Kind, row.ID)},
		count: 1,
		since: since,
	}, false
}

// settleConnectionAlerts raises and clears the failing alerts of the
// repository's connections, and clears those of connections that are gone. It
// goes by what stands, so a connection that an older server lost gets its
// alert too.
func (ds *dataset) settleConnectionAlerts(ctx context.Context) error {
	rows, err := ds.liveRowsOf(ctx, vocabulary.KindLLMMCPServer)
	if err != nil {
		return err
	}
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
