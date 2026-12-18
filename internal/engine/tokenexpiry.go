package engine

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/geoah/substrate/internal/substrate"
)

// The maximum runs from creation, including for credentials issued before
// the operator set or shortened it. Neither use nor an app check-in moves it.
// New tokens store the same deadline so relaxing the limit cannot extend them.
func (s *service) tokenExpiry(created time.Time, expires *time.Time) *time.Time {
	if s.tokenMaxAge == 0 {
		return expires
	}
	limit := created.UTC().Add(s.tokenMaxAge)
	return earlierExpiry(expires, &limit)
}

func earlierExpiry(expires, limit *time.Time) *time.Time {
	if expires == nil || (limit != nil && limit.Before(*expires)) {
		return limit
	}
	return expires
}

// An unreadable expiry cannot be treated as absent, even under a finite cap.
func (s *service) checkedTokenExpiry(created time.Time, stamp sql.NullString) (*time.Time, error) {
	expires := parseStamp(stamp)
	if stamp.Valid && expires == nil {
		return nil, fmt.Errorf("%w: token expiry unreadable", substrate.ErrAuth)
	}
	expires = s.tokenExpiry(created, expires)
	if expires != nil && !nowUTC().Before(*expires) {
		return nil, fmt.Errorf("%w: token expired", substrate.ErrAuth)
	}
	return expires, nil
}

func (s *service) liveTokenExpiry(row *erow) (*time.Time, error) {
	raw, present := row.Props["expiresAt"]
	stamp, _ := raw.(string)
	return s.checkedTokenExpiry(row.CreatedAt, sql.NullString{String: stamp, Valid: present})
}
