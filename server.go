package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/festival-season-indent-planner/internal/indent"
)

const maxBodyBytes = 1 << 20 // 1 MiB; the interface never sends more than one form

// Server wires the local interface and the JSON API over one Store. The
// interface is served from the binary and talks to /api on the same address.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux()}
	s.mux.Handle("GET /", http.FileServerFS(ui))
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/indent", s.handleIndent)
	s.mux.HandleFunc("GET /api/indent.csv", s.handleIndentCSV)
	s.mux.HandleFunc("PUT /api/plan", s.handlePutPlan)
	s.mux.HandleFunc("PUT /api/sku", s.handlePutSKU)
	s.mux.HandleFunc("DELETE /api/sku", s.handleDeleteSKU)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	// A page on another site cannot drive this API from the owner's browser:
	// every write must carry the JSON content type, which a cross-site form
	// cannot send without a preflight this server never answers.
	if r.Method != http.MethodGet && !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		writeError(w, http.StatusUnsupportedMediaType, fmt.Errorf("send JSON"))
		return
	}
	s.mux.ServeHTTP(w, r)
}

type stateResponse struct {
	DataFile  string            `json:"dataFile"`
	Plan      indent.PlanInput  `json:"plan"`
	Saved     bool              `json:"saved"`
	SKUs      []indent.SKUInput `json:"skus"`
	Currency  indent.Currency   `json:"currency"`
	MinorName string            `json:"minorName"`
	OwnGrowth []string          `json:"ownGrowth,omitempty"`
	Missing   []string          `json:"missing"`
	Defaults  map[string]string `json:"defaults"`
}

func (s *Server) state(own []string) stateResponse {
	out := stateResponse{DataFile: s.store.Path(), SKUs: []indent.SKUInput{}, OwnGrowth: own,
		Defaults: map[string]string{"shortfall": indent.FormatPercent(indent.DefaultShortfallBP), "clearWeeks": fmt.Sprint(indent.DefaultClearWeeks)}}
	s.store.Read(func(p *indent.Plan) {
		out.Plan = p.Input()
		out.Saved = p.Name != ""
		out.Currency, out.MinorName = p.Currency, p.Currency.MinorName()
		out.Missing = p.Missing()
		for _, sku := range p.SKUs {
			out.SKUs = append(out.SKUs, sku.Input())
		}
	})
	if out.Missing == nil {
		out.Missing = []string{}
	}
	return out
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.state(nil))
}

func (s *Server) compute() indent.Result {
	var res indent.Result
	s.store.Read(func(p *indent.Plan) { res = indent.Compute(p) })
	return res
}

func (s *Server) handleIndent(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.compute())
}

func (s *Server) handleIndentCSV(w http.ResponseWriter, r *http.Request) {
	res := s.compute()
	if !res.Ready {
		writeError(w, http.StatusConflict, fmt.Errorf("the plan is not complete: it needs %s", strings.Join(res.Missing, ", ")))
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	// A fixed filename: the plan's name and figures never go into it.
	w.Header().Set("Content-Disposition", `attachment; filename="festival-indent.csv"`)
	_ = indent.WriteCSV(w, res)
}

func (s *Server) handlePutPlan(w http.ResponseWriter, r *http.Request) {
	var in indent.PlanInput
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var own []string
	if err := s.store.Write(func(p *indent.Plan) error {
		var err error
		own, err = p.ApplyPlanInput(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, s.state(own))
}

func (s *Server) handlePutSKU(w http.ResponseWriter, r *http.Request) {
	var in indent.SKUInput
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved indent.SKU
	if err := s.store.Write(func(p *indent.Plan) error {
		var err error
		saved, err = p.PutSKU(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved.Input())
}

func (s *Server) handleDeleteSKU(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("code")
	if err := s.store.Write(func(p *indent.Plan) error {
		if !p.RemoveSKU(code) {
			return fmt.Errorf("no item %q is on the plan", code)
		}
		return nil
	}); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": code})
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
