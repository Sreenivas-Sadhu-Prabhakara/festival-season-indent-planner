package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newTestServer(t *testing.T, path string) *Server {
	t.Helper()
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		t.Fatal(err)
	}
	return NewServer(store, ui)
}

func call(t *testing.T, s *Server, method, path string, body any) (int, map[string]any, string) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	if method != http.MethodGet {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out, rec.Body.String()
}

var planBody = map[string]string{"name": "Diwali test", "market": "IN", "currency": "INR",
	"lastFrom": "2025-10-18", "lastTo": "2025-10-24", "thisFrom": "2026-11-06", "thisTo": "2026-11-12",
	"growth": "10", "budget": "60,000", "shortfall": "30", "clearWeeks": "8"}

var gheeBody = map[string]any{"code": "GHEE-1L", "name": "Ghee 1 litre", "unit": "pcs", "caseSize": "12", "caseCost": "6,000",
	"lastSold": "100", "weekly": "10", "onHand": "5", "onOrder": "0", "perishable": "no"}

func TestPlanSurvivesARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plan-data.json")
	s := newTestServer(t, path)
	if code, out, _ := call(t, s, "PUT", "/api/plan", planBody); code != 200 {
		t.Fatalf("plan: %d %v", code, out)
	}
	if code, out, _ := call(t, s, "PUT", "/api/sku", gheeBody); code != 200 {
		t.Fatalf("sku: %d %v", code, out)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("data file %v %v", info, err)
	}
	s = newTestServer(t, path) // a fresh process reading the same file
	_, out, _ := call(t, s, "GET", "/api/indent", nil)
	if out["fundedCost"] != "54000.00" || !strings.Contains(out["headline"].(string), "fits") {
		t.Errorf("after restart: %v", out)
	}
	_, out, _ = call(t, s, "GET", "/api/state", nil)
	if plan := out["plan"].(map[string]any); plan["budget"] != "60000.00" || plan["growth"] != "10" {
		t.Errorf("state after restart: %v", plan)
	}
}

func TestBadInputIsRefusedAndNothingIsSaved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plan-data.json")
	s := newTestServer(t, path)
	call(t, s, "PUT", "/api/plan", planBody)
	before, _ := os.ReadFile(path)
	bad := map[string]any{}
	for k, v := range gheeBody {
		bad[k] = v
	}
	bad["caseCost"] = "6,00,0"
	code, out, _ := call(t, s, "PUT", "/api/sku", bad)
	if code != 400 || !strings.Contains(out["error"].(string), "6,00,0") {
		t.Errorf("malformed cost: %d %v", code, out)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Error("a refused write changed the file")
	}
	if code, _, _ := call(t, s, "PUT", "/api/sku", map[string]any{"code": "X", "surprise": 1}); code != 400 {
		t.Error("an unknown field was accepted")
	}
	if code, _, _ := call(t, s, "DELETE", "/api/sku?code=NOPE", nil); code != 404 {
		t.Error("deleting a missing item did not say so")
	}
}

func TestWritesNeedJSON(t *testing.T) {
	s := newTestServer(t, filepath.Join(t.TempDir(), "plan-data.json"))
	req := httptest.NewRequest("PUT", "/api/plan", strings.NewReader("name=x"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("a form post was accepted: %d", rec.Code)
	}
}

func TestCSVExport(t *testing.T) {
	s := newTestServer(t, filepath.Join(t.TempDir(), "plan-data.json"))
	if code, _, _ := call(t, s, "GET", "/api/indent.csv", nil); code != http.StatusConflict {
		t.Errorf("an incomplete plan exported: %d", code)
	}
	call(t, s, "PUT", "/api/plan", planBody)
	call(t, s, "PUT", "/api/sku", gheeBody)
	req := httptest.NewRequest("GET", "/api/indent.csv", nil)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, "repeat-seller,GHEE-1L,Ghee 1 litre,pcs,12,9,108,6000.00,54000.00,INR") {
		t.Errorf("csv %d: %s", rec.Code, body)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "festival-indent.csv") || strings.Contains(cd, "Diwali") {
		t.Errorf("filename %q", cd)
	}
}

func TestInterfaceIsServed(t *testing.T) {
	s := newTestServer(t, filepath.Join(t.TempDir(), "plan-data.json"))
	for _, path := range []string{"/", "/assets/app.js", "/assets/style.css"} {
		if code, _, _ := call(t, s, "GET", path, nil); code != 200 {
			t.Errorf("%s: %d", path, code)
		}
	}
}

// Trap 23: a damaged file must not open as an empty plan.
func TestDamagedFileIsRefused(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{"empty": "", "cut": `{"name":"Diwali","skus":[{"code":"A"`, "badmoney": `{"budget":"1,5"}`} {
		path := filepath.Join(dir, name+"-data.json")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenStore(path); err == nil || !strings.Contains(err.Error(), "backup") {
			t.Errorf("%s file opened: %v", name, err)
		}
	}
	if s, err := OpenStore(filepath.Join(dir, "absent-data.json")); err != nil || s == nil {
		t.Errorf("a missing file should start a new plan: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "absent-data.json")); err == nil {
		t.Error("opening created a file before anything was saved")
	}
}

// Review: a file that parses but holds figures the forms would refuse (a case
// of 0 units, a date that is not a date, an unknown currency, one code twice)
// used to open: the first made every indent request panic, the second was
// sized against a nonsense window, the third was relabelled INR.
func TestDamagedFiguresInTheFileAreRefused(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good-data.json")
	s := newTestServer(t, good)
	call(t, s, "PUT", "/api/plan", planBody)
	call(t, s, "PUT", "/api/sku", gheeBody)
	sugar := map[string]any{"code": "SUGAR", "name": "Sugar", "unit": "kg", "caseSize": "50", "caseCost": "2250", "lastSold": "300",
		"ranOut": true, "ranOutOn": "2025-10-21", "weekly": "80", "onHand": "20", "onOrder": "0", "perishable": "no"}
	if code, out, _ := call(t, s, "PUT", "/api/sku", sugar); code != 200 {
		t.Fatalf("sugar: %d %v", code, out)
	}
	// A window changed after a ran-out date is a state the tool shows as not
	// sized; the file holding it must still open.
	shorter := map[string]string{}
	for k, v := range planBody {
		shorter[k] = v
	}
	shorter["lastTo"] = "2025-10-20"
	if code, out, _ := call(t, s, "PUT", "/api/plan", shorter); code != 200 {
		t.Fatalf("plan: %d %v", code, out)
	}
	if _, err := OpenStore(good); err != nil {
		t.Fatalf("a good file was refused: %v", err)
	}
	raw, err := os.ReadFile(good)
	if err != nil {
		t.Fatal(err)
	}
	var dup map[string]any
	_ = json.Unmarshal(raw, &dup)
	skus := dup["skus"].([]any)
	dup["skus"] = append(skus, skus[0])
	dupRaw, _ := json.Marshal(dup)
	for name, content := range map[string]string{
		"zero-case": strings.Replace(string(raw), `"caseSize": "12"`, `"caseSize": "0"`, 1),
		"bad-date":  strings.Replace(string(raw), `"lastTo": "2025-10-20"`, `"lastTo": "garbage"`, 1),
		"currency":  strings.Replace(string(raw), `"currency": "INR"`, `"currency": "USD"`, 1),
		"duplicate": string(dupRaw),
	} {
		if content == string(raw) {
			t.Fatalf("%s: the replacement did not apply", name)
		}
		path := filepath.Join(dir, name+"-data.json")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenStore(path); err == nil || !strings.Contains(err.Error(), "backup") {
			t.Errorf("%s file opened: %v", name, err)
		}
	}
}

// Review: the shared stylesheet gives .btnrow display:flex, which beats the
// hidden attribute, so an unsized plan offered a CSV download that failed; and
// the error box scrolled up under the sticky top bar, hiding which field it named.
func TestAppStylesKeepHiddenButtonsHiddenAndErrorsInView(t *testing.T) {
	css, err := fs.ReadFile(webFiles, "web/assets/app.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range []string{".btnrow[hidden] { display: none; }", "scroll-margin-top"} {
		if !strings.Contains(string(css), rule) {
			t.Errorf("app.css lacks %q", rule)
		}
	}
}
