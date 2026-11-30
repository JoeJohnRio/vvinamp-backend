package controller

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func newTestVisitController() (*VisitController, *[]*VisitEvent, *int) {
	saved := []*VisitEvent{}
	lookups := 0
	v := &VisitController{
		save: func(_ context.Context, e *VisitEvent) error { saved = append(saved, e); return nil },
		locate: func(net.IP) (string, string) {
			lookups++
			return "Berlin", "DE"
		},
		logger: zap.NewNop(),
		visits: map[string]*visitInfo{},
	}
	return v, &saved, &lookups
}

func postVisit(v *VisitController, body string) int {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	v.Register(r)
	req := httptest.NewRequest(http.MethodPost, "/v1/visit", strings.NewReader(body))
	req.Header.Set("Content-Type", "text/plain;charset=UTF-8")
	req.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) Mobile/15E148 Safari/604.1")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w.Code
}

func TestVisitIsSavedWithCityAndWithoutTheIP(t *testing.T) {
	v, saved, lookups := newTestVisitController()

	for _, event := range []string{"open", "play"} {
		code := postVisit(v, `{"visitId":"7f3a1c2b-0000","ref":"Acme-Sarah","event":"`+event+`","detail":"Masterpiece"}`)
		if code != http.StatusNoContent {
			t.Fatalf("%s: status %d", event, code)
		}
	}
	if len(*saved) != 2 || *lookups != 1 {
		t.Fatalf("want 2 events and 1 city lookup per visit, got %d and %d", len(*saved), *lookups)
	}
	e := (*saved)[1]
	if e.Ref != "acme-sarah" || e.City != "Berlin" || e.Country != "DE" || e.Device != "mobile, Safari" || e.Event != "play" {
		t.Fatalf("unexpected event %+v", e)
	}
}

func TestVisitRejectsBadInput(t *testing.T) {
	v, saved, _ := newTestVisitController()
	for _, body := range []string{
		`not json`,
		`{"visitId":"short","event":"open"}`,
		`{"visitId":"7f3a1c2b-0000","event":"delete_everything"}`,
		`{"visitId":"7f3a1c2b-0000","event":"open","ref":"<script>"}`,
	} {
		if code := postVisit(v, body); code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", body, code)
		}
	}
	if len(*saved) != 0 {
		t.Fatalf("nothing should be saved, got %d", len(*saved))
	}
}

func TestVisitStopsSavingAfterTheCap(t *testing.T) {
	v, saved, _ := newTestVisitController()
	for i := 0; i < maxEventsPerVisit+5; i++ {
		postVisit(v, `{"visitId":"7f3a1c2b-0000","event":"play"}`)
	}
	if len(*saved) != maxEventsPerVisit {
		t.Fatalf("saved %d, want %d", len(*saved), maxEventsPerVisit)
	}
}
