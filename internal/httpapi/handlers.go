package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"rewardengine/internal/domain"
	"rewardengine/internal/rules"
	"rewardengine/internal/sampledata"
	"rewardengine/internal/service"
	"rewardengine/internal/store"
)

const maxJSONBody = 4 << 20

// apiError is the one error shape every endpoint returns.
type apiError struct {
	Code      string              `json:"code"`
	Message   string              `json:"message"`
	Fields    []domain.FieldError `json:"fields,omitempty"`
	RowErrors []service.RowError  `json:"rowErrors,omitempty"`
	RequestID string              `json:"requestId,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, r *http.Request, status int, code, msg string) {
	writeJSON(w, status, map[string]apiError{"error": {Code: code, Message: msg, RequestID: requestIDOf(r)}})
}

// fail maps service errors to HTTP status codes.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var ve *domain.ValidationError
	switch {
	case errors.As(err, &ve):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]apiError{"error": {Code: "validation_failed", Message: "please fix the highlighted fields", Fields: ve.Errors, RequestID: requestIDOf(r)}})
	case errors.Is(err, domain.ErrNotFound):
		writeError(w, r, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, domain.ErrConflict):
		writeError(w, r, http.StatusConflict, "conflict", err.Error()+": someone else changed it, or the code is already used. Reload and try again.")
	case errors.Is(err, domain.ErrDuplicateInProg):
		writeError(w, r, http.StatusConflict, "in_progress", "this transaction is being processed right now; retry shortly")
	case errors.Is(err, domain.ErrInvalidState):
		writeError(w, r, http.StatusConflict, "invalid_state", err.Error())
	case errors.Is(err, domain.ErrForbidden):
		writeError(w, r, http.StatusForbidden, "forbidden", err.Error())
	case errors.Is(err, r.Context().Err()) && r.Context().Err() != nil:
		writeError(w, r, 499, "cancelled", "the client went away")
	default:
		s.Log.Error("request failed", "request_id", requestIDOf(r), "route", r.Pattern, "err", err)
		writeError(w, r, http.StatusInternalServerError, "internal", "something went wrong; the request id is in X-Request-Id")
	}
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		msg := "invalid JSON: " + err.Error()
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			msg = "request body is too large"
		}
		writeError(w, r, http.StatusBadRequest, "bad_request", msg)
		return false
	}
	return true
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, r, http.StatusBadRequest, "bad_request", "campaign id must be a positive number")
		return 0, false
	}
	return id, true
}

// ---------- live path ----------

func (s *Server) evaluate(w http.ResponseWriter, r *http.Request) {
	var txn domain.Transaction
	if !decode(w, r, &txn) {
		return
	}
	res, err := s.Evaluations.Evaluate(r.Context(), &txn)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	status := http.StatusOK
	if res.Duplicate {
		w.Header().Set("Idempotent-Replay", "true")
	}
	writeJSON(w, status, res)
}

func (s *Server) reverse(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength != 0 && !decode(w, r, &body) {
		return
	}
	if body.Reason == "" {
		body.Reason = "reversed by " + actorOf(r)
	}
	res, err := s.Evaluations.Reverse(r.Context(), r.PathValue("id"), body.Reason)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) transactionRewards(w http.ResponseWriter, r *http.Request) {
	list, err := s.Ledger.RewardsByTransaction(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if list == nil {
		list = []domain.Reward{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"transactionId": r.PathValue("id"), "rewards": list})
}

func (s *Server) searchRewards(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.RewardFilter{UserID: q.Get("userId"), TransactionID: q.Get("transactionId"), Status: strings.ToUpper(q.Get("status"))}
	f.CampaignID, _ = strconv.ParseInt(q.Get("campaignId"), 10, 64)
	f.Limit, _ = strconv.Atoi(q.Get("limit"))
	f.Offset, _ = strconv.Atoi(q.Get("offset"))
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 50
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	list, total, err := s.Ledger.SearchRewards(r.Context(), f)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if list == nil {
		list = []domain.Reward{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list, "total": total, "limit": f.Limit, "offset": f.Offset})
}

// ---------- campaigns ----------

func (s *Server) listCampaigns(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.CampaignFilter{Search: strings.TrimSpace(q.Get("q"))}
	for _, st := range strings.Split(q.Get("status"), ",") {
		if st = strings.TrimSpace(strings.ToUpper(st)); st != "" {
			f.Statuses = append(f.Statuses, domain.CampaignStatus(st))
		}
	}
	list, err := s.Campaigns.List(r.Context(), f)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if list == nil {
		list = []*domain.Campaign{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) createCampaign(w http.ResponseWriter, r *http.Request) {
	var c domain.Campaign
	if !decode(w, r, &c) {
		return
	}
	saved, err := s.Campaigns.Create(r.Context(), actorOf(r), &c)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Location", fmt.Sprintf("/api/v1/campaigns/%d", saved.ID))
	writeJSON(w, http.StatusCreated, saved)
}

func (s *Server) validateCampaign(w http.ResponseWriter, r *http.Request) {
	var c domain.Campaign
	if !decode(w, r, &c) {
		return
	}
	if err := s.Campaigns.Validate(&c); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"valid": true})
}

func (s *Server) getCampaign(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	c, err := s.Campaigns.Get(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("ETag", strconv.Itoa(c.Version))
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) updateCampaign(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var c domain.Campaign
	if !decode(w, r, &c) {
		return
	}
	version := c.Version
	if m := strings.Trim(r.Header.Get("If-Match"), `"`); m != "" {
		version, _ = strconv.Atoi(m)
	}
	if version <= 0 {
		writeError(w, r, http.StatusBadRequest, "bad_request", "send the version you edited (in the body or an If-Match header)")
		return
	}
	saved, err := s.Campaigns.Update(r.Context(), actorOf(r), id, &c, version)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) transition(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		Note    string `json:"note"`
		Version int    `json:"version"`
	}
	if r.ContentLength != 0 && !decode(w, r, &body) {
		return
	}
	c, err := s.Campaigns.Transition(r.Context(), actorOf(r), id, strings.ToLower(r.PathValue("action")), body.Note, body.Version)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) cloneCampaign(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		Code string `json:"code"`
		Name string `json:"name"`
	}
	if !decode(w, r, &body) {
		return
	}
	c, err := s.Campaigns.Clone(r.Context(), actorOf(r), id, body.Code, body.Name)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) audit(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	list, err := s.Campaigns.Audit(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if list == nil {
		list = []store.AuditEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

// ---------- meta, dashboard, dry run ----------

func (s *Server) meta(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"fields":        rules.BuiltinFields,
		"operators":     rules.Operators,
		"rewardTypes":   domain.AllRewardTypes,
		"statuses":      []domain.CampaignStatus{domain.StatusDraft, domain.StatusPendingApproval, domain.StatusActive, domain.StatusPaused, domain.StatusEnded, domain.StatusArchived},
		"nthModes":      []string{domain.NthNone, domain.NthEvery, domain.NthExact, domain.NthFirstN},
		"nthScopes":     []string{domain.ScopeLifetime, domain.ScopeDaily, domain.ScopeMonthly},
		"scheduleModes": []string{domain.ReleaseInstant, domain.ReleaseDelayed, domain.ReleaseFixedDate, domain.ReleaseEndOfMonth, domain.ReleaseEndOfCampaign},
		"expiryModes":   []string{domain.ExpiryNever, domain.ExpiryDaysAfter, domain.ExpiryFixedDate, domain.ExpiryEndOfMonth},
		"server":        s.Info,
	})
}

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request) {
	d, err := s.Dashboard.Get(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) dryRun(w http.ResponseWriter, r *http.Request) {
	var req struct {
		service.DryRunRequest
		Dataset string `json:"dataset,omitempty"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Dataset != "" {
		raw, err := sampledata.CSV(req.Dataset)
		if err != nil {
			s.fail(w, r, fmt.Errorf("%v: %w", err, domain.ErrNotFound))
			return
		}
		txns, rowErrs, err := service.ParseTransactionsCSV(bytes.NewReader(raw), s.Loc, s.MaxRows)
		if err != nil || len(rowErrs) > 0 {
			s.fail(w, r, fmt.Errorf("bundled dataset is broken: %v %v", err, rowErrs))
			return
		}
		req.Transactions = append(req.Transactions, txns...)
	}
	s.runDry(w, r, req.DryRunRequest, nil)
}

// dryRunCSV takes multipart form fields: file (CSV), campaignIds (comma list),
// includeActive (true/false), draft (campaign JSON, optional).
func (s *Server) dryRunCSV(w http.ResponseWriter, r *http.Request) {
	limit := s.MaxCSVBytes
	if limit <= 0 {
		limit = 20 << 20
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		writeError(w, r, http.StatusBadRequest, "bad_request", "send a multipart form with a CSV in the field 'file' (max "+strconv.FormatInt(limit>>20, 10)+" MB): "+err.Error())
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "bad_request", "the form field 'file' with the CSV is missing")
		return
	}
	defer file.Close()
	var req service.DryRunRequest
	for _, p := range strings.Split(r.FormValue("campaignIds"), ",") {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		id, err := strconv.ParseInt(p, 10, 64)
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "bad_request", "campaignIds must be a comma-separated list of numbers")
			return
		}
		req.CampaignIDs = append(req.CampaignIDs, id)
	}
	req.IncludeActive, _ = strconv.ParseBool(r.FormValue("includeActive"))
	if d := r.FormValue("draft"); d != "" {
		var c domain.Campaign
		if err := json.Unmarshal([]byte(d), &c); err != nil {
			writeError(w, r, http.StatusBadRequest, "bad_request", "draft is not valid campaign JSON: "+err.Error())
			return
		}
		req.Draft = &c
	}
	txns, rowErrs, err := service.ParseTransactionsCSV(io.LimitReader(file, limit), s.Loc, s.MaxRows)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]apiError{"error": {Code: "bad_csv", Message: err.Error(), RequestID: requestIDOf(r)}})
		return
	}
	if len(txns) == 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]apiError{"error": {Code: "bad_csv", Message: "no usable rows in the file", RowErrors: firstN(rowErrs, 50), RequestID: requestIDOf(r)}})
		return
	}
	req.Transactions = txns
	s.runDry(w, r, req, rowErrs)
}

func firstN(e []service.RowError, n int) []service.RowError {
	if len(e) > n {
		return e[:n]
	}
	return e
}

func (s *Server) runDry(w http.ResponseWriter, r *http.Request, req service.DryRunRequest, parseErrs []service.RowError) {
	rep, err := s.DryRuns.Run(r.Context(), req)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if len(parseErrs) > 0 {
		rep.Errors = append(firstN(parseErrs, 200), rep.Errors...)
		rep.Summary.RowsSkipped += len(parseErrs)
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) datasets(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"items": sampledata.Datasets})
}

func (s *Server) downloadDataset(w http.ResponseWriter, r *http.Request) {
	raw, err := sampledata.CSV(r.PathValue("name"))
	if err != nil {
		writeError(w, r, http.StatusNotFound, "not_found", err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", `attachment; filename="`+r.PathValue("name")+`.csv"`)
	w.Write(raw)
}
