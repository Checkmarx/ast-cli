package wrappers

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

const forbiddenStatusError = "response status code 403"

func newResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}
}

func TestHandleScanCreateResponse_ForbiddenAndUnavailableReturnErrorModel(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		body    string
		code    int
		message string
	}{
		{"403 license required", http.StatusForbidden,
			`{"message":"Checkmarx Credits license required to use Fusion","type":"ERROR","code":214}`,
			214, "Checkmarx Credits license required to use Fusion"},
		{"403 insufficient credits", http.StatusForbidden,
			`{"message":"Insufficient Fusion credits to run this scan.","type":"ERROR","code":216}`,
			216, "Insufficient Fusion credits to run this scan."},
		{"503 unavailable", http.StatusServiceUnavailable,
			`{"message":"Fusion is temporarily unavailable","type":"ERROR","code":215}`,
			215, "Fusion is temporarily unavailable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := newResponse(tc.status, tc.body)
			defer func() { _ = resp.Body.Close() }()
			scan, errorModel, err := handleScanCreateResponse(resp, nil)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if scan != nil {
				t.Fatalf("expected no scan, got %+v", scan)
			}
			if errorModel == nil || errorModel.Code != tc.code || errorModel.Message != tc.message {
				t.Fatalf("unexpected error model: %+v", errorModel)
			}
		})
	}
}

func TestHandleScanCreateResponse_ForbiddenWithoutErrorModelKeepsStatusError(t *testing.T) {
	for _, body := range []string{"<html>Forbidden</html>", "", `{"other":"field"}`} {
		resp := newResponse(http.StatusForbidden, body)
		scan, errorModel, err := handleScanCreateResponse(resp, nil)
		_ = resp.Body.Close()
		if scan != nil || errorModel != nil {
			t.Fatalf("body %q: expected only an error, got scan=%+v errorModel=%+v", body, scan, errorModel)
		}
		if err == nil || err.Error() != forbiddenStatusError {
			t.Fatalf("body %q: unexpected error: %v", body, err)
		}
	}
}

func TestHandleScanCreateResponse_CreatedIsParsed(t *testing.T) {
	resp := newResponse(http.StatusCreated, `{"id":"scan-1"}`)
	defer func() { _ = resp.Body.Close() }()
	scan, errorModel, err := handleScanCreateResponse(resp, nil)
	if err != nil || errorModel != nil || scan == nil || scan.ID != "scan-1" {
		t.Fatalf("unexpected result: scan=%+v errorModel=%+v err=%v", scan, errorModel, err)
	}
}

// Getting a scan is not changed: a 403 keeps the status code error, whatever the body says.
func TestHandleScanResponseWithBody_ForbiddenIsUnchanged(t *testing.T) {
	body := `{"message":"Checkmarx Credits license required to use Fusion","type":"ERROR","code":214}`
	resp := newResponse(http.StatusForbidden, body)
	defer func() { _ = resp.Body.Close() }()
	scan, errorModel, err := handleScanResponseWithBody(resp, nil, http.StatusOK)
	if scan != nil || errorModel != nil {
		t.Fatalf("expected only an error, got scan=%+v errorModel=%+v", scan, errorModel)
	}
	if err == nil || err.Error() != forbiddenStatusError {
		t.Fatalf("unexpected error: %v", err)
	}
}
