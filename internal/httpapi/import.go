package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/oauth"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

const (
	maxImportBody  = 32 << 20
	maxImportItems = 5000
)

type importPayload struct {
	Episodes   []store.Episode  `json:"episodes"`
	Facts      []store.Fact     `json:"facts"`
	Boundaries []store.Boundary `json:"boundaries"`
}

type importCount struct {
	Received int `json:"received"`
	Imported int `json:"imported"`
	Existing int `json:"existing"`
}

type importSummary struct {
	Episodes   importCount `json:"episodes"`
	Facts      importCount `json:"facts"`
	Boundaries importCount `json:"boundaries"`
}

// handleImport answers POST /v1/import: a bearer token with the `sync` scope
// pushes episodes, facts and boundaries from a local database into the
// caller's store. Everything is idempotent by id: existing rows are kept.
func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r.Context())
	if !containsWire(p.Scopes, oauth.ScopeSync) {
		writeHTTPError(w, http.StatusForbidden, "scope_denied", "the token does not include the sync scope")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxImportBody)
	var in importPayload
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeHTTPError(w, http.StatusBadRequest, "invalid_input", "body must be a JSON object with episodes, facts and boundaries")
		return
	}
	if len(in.Episodes) > maxImportItems || len(in.Facts) > maxImportItems || len(in.Boundaries) > maxImportItems {
		writeHTTPError(w, http.StatusBadRequest, "invalid_input", "at most 5000 items per array")
		return
	}
	st := s.dataStore(r.Context())
	var sum importSummary
	for i, e := range in.Episodes {
		sum.Episodes.Received++
		inserted, err := st.ImportEpisode(r.Context(), e)
		if err != nil {
			writeHTTPError(w, http.StatusBadRequest, "invalid_input", "episode at index "+strconv.Itoa(i)+" is invalid")
			return
		}
		if inserted {
			sum.Episodes.Imported++
		} else {
			sum.Episodes.Existing++
		}
	}
	for i, f := range in.Facts {
		sum.Facts.Received++
		inserted, err := st.ImportFact(r.Context(), f)
		if err != nil {
			writeHTTPError(w, http.StatusBadRequest, "invalid_input", "fact at index "+strconv.Itoa(i)+" is invalid")
			return
		}
		if inserted {
			sum.Facts.Imported++
		} else {
			sum.Facts.Existing++
		}
	}
	for i, b := range in.Boundaries {
		sum.Boundaries.Received++
		inserted, err := st.ImportBoundary(r.Context(), b)
		if err != nil {
			writeHTTPError(w, http.StatusBadRequest, "invalid_input", "boundary at index "+strconv.Itoa(i)+" is invalid")
			return
		}
		if inserted {
			sum.Boundaries.Imported++
		} else {
			sum.Boundaries.Existing++
		}
	}
	total := sum.Episodes.Imported + sum.Facts.Imported + sum.Boundaries.Imported
	if err := st.AppendAudit(r.Context(), store.AuditEntry{
		Actor:       "http:" + p.ClientID,
		Action:      "sync",
		ResultIDs:   []string{},
		ResultCount: total,
	}); err != nil {
		writeHTTPError(w, http.StatusInternalServerError, "internal", "could not record the sync")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(sum)
}

func containsWire(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
