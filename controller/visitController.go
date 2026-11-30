package controller

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"vvinamp/database/postgre"

	"github.com/gin-gonic/gin"
	"github.com/oschwald/maxminddb-golang"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// VisitEvent is one thing a web visitor did. The visitor's IP address is never stored, only the city it maps to.
type VisitEvent struct {
	ID        uint      `gorm:"primaryKey"`
	VisitID   string    `gorm:"size:64;index;not null"`
	Ref       string    `gorm:"size:64;index"`
	City      string    `gorm:"size:100"`
	Country   string    `gorm:"size:2"`
	Device    string    `gorm:"size:40"`
	Event     string    `gorm:"size:30;not null"`
	Detail    string    `gorm:"size:160"`
	CreatedAt time.Time `gorm:"index"`
}

const (
	visitRetention     = 90 * 24 * time.Hour
	maxEventsPerVisit  = 200
	defaultGeoDatabase = "/app/geo/dbip-city-lite.mmdb"
)

var (
	visitEvents = map[string]bool{"open": true, "portfolio": true, "guest_login": true, "play": true, "open_player": true}
	refPattern  = regexp.MustCompile(`^[a-z0-9_-]{1,64}$`)
	idPattern   = regexp.MustCompile(`^[A-Za-z0-9-]{8,64}$`)
)

type VisitControllerTarget struct {
	fx.In
	Connection *postgre.Connection
	Logger     *zap.Logger
}

type visitInfo struct {
	events                int
	city, country, device string
}

// VisitController records what web visitors do, so the owner can see which shared link was opened and from where.
type VisitController struct {
	save   func(context.Context, *VisitEvent) error
	locate func(net.IP) (city, country string)
	logger *zap.Logger

	mu     sync.Mutex
	visits map[string]*visitInfo
}

func NewVisitController(target VisitControllerTarget) (Result, error) {
	db, err := target.Connection.Client()
	if err != nil {
		return Result{}, err
	}
	if err := db.AutoMigrate(&VisitEvent{}); err != nil {
		return Result{}, err
	}

	v := &VisitController{
		save:   func(ctx context.Context, e *VisitEvent) error { return db.WithContext(ctx).Create(e).Error },
		locate: openGeoDatabase(target.Logger),
		logger: target.Logger,
		visits: map[string]*visitInfo{},
	}
	go v.pruneDaily(db)
	return Result{Controller: v}, nil
}

// openGeoDatabase loads DB-IP City Lite (downloaded into the image by the Dockerfile). Without it, visits are
// still recorded, just without a city.
func openGeoDatabase(logger *zap.Logger) func(net.IP) (string, string) {
	path := os.Getenv("GEOIP_DB_PATH")
	if path == "" {
		path = defaultGeoDatabase
	}
	reader, err := maxminddb.Open(path)
	if err != nil {
		logger.Warn("visit city lookup is off: geo database not found", zap.String("path", path), zap.Error(err))
		return func(net.IP) (string, string) { return "", "" }
	}
	return func(ip net.IP) (string, string) {
		var record struct {
			City struct {
				Names map[string]string `maxminddb:"names"`
			} `maxminddb:"city"`
			Country struct {
				ISOCode string `maxminddb:"iso_code"`
			} `maxminddb:"country"`
		}
		if ip == nil || reader.Lookup(ip, &record) != nil {
			return "", ""
		}
		return record.City.Names["en"], record.Country.ISOCode
	}
}

func (v *VisitController) pruneDaily(db *gorm.DB) {
	for {
		cutoff := time.Now().Add(-visitRetention)
		if err := db.Where("created_at < ?", cutoff).Delete(&VisitEvent{}).Error; err != nil {
			v.logger.Warn("failed to delete old visit events", zap.Error(err))
		}
		// shortcut: the per-visit counters are only needed while a visit is going on, so they're dropped daily too.
		v.mu.Lock()
		v.visits = map[string]*visitInfo{}
		v.mu.Unlock()
		time.Sleep(24 * time.Hour)
	}
}

func (v *VisitController) Register(r *gin.Engine) {
	r.POST("/v1/visit", CORSMiddleware(), v.Record)
	r.OPTIONS("/v1/visit", CORSMiddleware())
}

// Record stores one visit event. The app sends it with navigator.sendBeacon as plain text, so it is read as JSON
// whatever the content type says.
func (v *VisitController) Record(c *gin.Context) {
	var body struct {
		VisitID string `json:"visitId"`
		Ref     string `json:"ref"`
		Event   string `json:"event"`
		Detail  string `json:"detail"`
	}
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, 2048))
	if err != nil || json.Unmarshal(raw, &body) != nil {
		c.Status(http.StatusBadRequest)
		return
	}
	ref := strings.ToLower(strings.TrimSpace(body.Ref))
	if !idPattern.MatchString(body.VisitID) || !visitEvents[body.Event] || (ref != "" && !refPattern.MatchString(ref)) {
		c.Status(http.StatusBadRequest)
		return
	}

	v.mu.Lock()
	info := v.visits[body.VisitID]
	if info == nil {
		city, country := v.locate(net.ParseIP(c.ClientIP()))
		info = &visitInfo{city: city, country: country, device: deviceOf(c.Request.UserAgent())}
		v.visits[body.VisitID] = info
	}
	info.events++
	tooMany := info.events > maxEventsPerVisit
	event := &VisitEvent{
		VisitID: body.VisitID,
		Ref:     ref,
		City:    info.city,
		Country: info.country,
		Device:  info.device,
		Event:   body.Event,
		Detail:  truncate(body.Detail, 160),
	}
	v.mu.Unlock()

	if tooMany {
		c.Status(http.StatusTooManyRequests)
		return
	}
	if err := v.save(c.Request.Context(), event); err != nil {
		v.logger.Warn("failed to save visit event", zap.Error(err))
		c.Status(http.StatusInternalServerError)
		return
	}
	c.Status(http.StatusNoContent)
}

// deviceOf turns a user agent into something short like "mobile, Chrome".
func deviceOf(userAgent string) string {
	ua := strings.ToLower(userAgent)
	kind := "desktop"
	if strings.Contains(ua, "mobi") || strings.Contains(ua, "android") || strings.Contains(ua, "iphone") {
		kind = "mobile"
	} else if strings.Contains(ua, "ipad") || strings.Contains(ua, "tablet") {
		kind = "tablet"
	}
	browser := "other"
	switch {
	case strings.Contains(ua, "edg/"):
		browser = "Edge"
	case strings.Contains(ua, "firefox/"):
		browser = "Firefox"
	case strings.Contains(ua, "chrome/") || strings.Contains(ua, "crios/"):
		browser = "Chrome"
	case strings.Contains(ua, "safari/"):
		browser = "Safari"
	}
	return kind + ", " + browser
}

func truncate(s string, max int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > max {
		return string(r[:max])
	}
	return s
}
