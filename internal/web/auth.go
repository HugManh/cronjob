package view

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/CloudyKit/jet/v6"
	"github.com/HugManh/cronjob/internal/model"
	"github.com/HugManh/cronjob/internal/service"
	"github.com/HugManh/cronjob/pkg/logger"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	sessionCookie    = "dino_session"
	sessionLifetime  = 7 * 24 * time.Hour
	loginWindow      = 15 * time.Minute
	loginMaxAttempts = 10
	// CronPath starts the due jobs when an outside scheduler calls it.
	CronPath = "/cron/tick"
)

// Auth protects the web interface and API with one administrator login.
type Auth struct {
	username     string
	passwords    []string
	key          []byte
	secureCookie bool
}

// NewAuth accepts any of the given passwords. Empty ones are ignored.
func NewAuth(username string, passwords []string, secret string, secureCookie bool) *Auth {
	// Including the login in the key signs everyone out when it changes.
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("session\x00" + username))
	var accepted []string
	for _, password := range passwords {
		if password != "" {
			mac.Write([]byte("\x00" + password))
			accepted = append(accepted, password)
		}
	}
	return &Auth{username: username, passwords: accepted, key: mac.Sum(nil), secureCookie: secureCookie}
}

func (a *Auth) sign(value string) string {
	mac := hmac.New(sha256.New, a.key)
	mac.Write([]byte(value))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (a *Auth) newSession(now time.Time) string {
	expiry := strconv.FormatInt(now.Add(sessionLifetime).Unix(), 10)
	return expiry + "." + a.sign(expiry)
}

func (a *Auth) validSession(session string, now time.Time) bool {
	expiry, signature, found := strings.Cut(session, ".")
	if !found || !hmac.Equal([]byte(signature), []byte(a.sign(expiry))) {
		return false
	}
	seconds, err := strconv.ParseInt(expiry, 10, 64)
	return err == nil && now.Unix() < seconds
}

func (a *Auth) validLogin(username, password string) bool {
	// Comparing signatures hides the length of the expected values.
	usernameOK := hmac.Equal([]byte(a.sign(username)), []byte(a.sign(a.username)))
	passwordOK := false
	for _, accepted := range a.passwords {
		if hmac.Equal([]byte(a.sign(password)), []byte(a.sign(accepted))) {
			passwordOK = true
		}
	}
	return usernameOK && passwordOK
}

func (a *Auth) setCookie(c *gin.Context, value string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name: sessionCookie, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: a.secureCookie || c.Request.TLS != nil, SameSite: http.SameSiteLaxMode,
	})
}

// Require blocks every route except the login page and routes that check their own secret.
func (a *Auth) Require(c *gin.Context) {
	path := c.Request.URL.Path
	if path == "/login" || path == "/favicon.png" || path == CronPath ||
		path == HealthPath || path == ReadyPath ||
		strings.HasPrefix(path, service.TelegramWebhookPath) {
		c.Next()
		return
	}
	session, err := c.Cookie(sessionCookie)
	if err != nil || !a.validSession(session, time.Now()) {
		switch {
		case c.GetHeader("HX-Request") != "":
			c.Header("HX-Redirect", "/login")
			c.AbortWithStatus(http.StatusUnauthorized)
		case strings.HasPrefix(path, "/api/") || c.Request.Method != http.MethodGet:
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "login required"})
		default:
			c.Redirect(http.StatusSeeOther, "/login?next="+url.QueryEscape(c.Request.URL.RequestURI()))
			c.Abort()
		}
		return
	}
	safe := c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead
	if !safe && c.GetHeader("Origin") != "" && !sameOrigin(c) {
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "cross-site request"})
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Next()
}

// RegisterRoutes adds the login and logout pages.
func (a *Auth) RegisterRoutes(router gin.IRoutes, db *gorm.DB) {
	render := func(c *gin.Context, status int, username, next, message string) {
		vars := make(jet.VarMap)
		vars.Set("Title", "Đăng nhập")
		vars.Set("Username", username)
		vars.Set("Next", next)
		vars.Set("Error", message)
		c.Header("Cache-Control", "no-store")
		renderPage(c, "pages/login", status, vars)
	}
	router.GET("/login", func(c *gin.Context) {
		render(c, http.StatusOK, "", safeNext(c.Query("next")), "")
	})
	router.POST("/login", func(c *gin.Context) {
		if !parseWebForm(c) {
			return
		}
		username := strings.TrimSpace(c.Request.PostForm.Get("username"))
		next := safeNext(c.Request.PostForm.Get("next"))
		blocked, err := loginBlocked(db.WithContext(c.Request.Context()), c.ClientIP(), time.Now())
		if err != nil {
			logger.Errorf("check login attempts: %v", err)
			c.String(http.StatusInternalServerError, "Không thể đăng nhập lúc này.")
			return
		}
		if blocked {
			render(c, http.StatusTooManyRequests, username, next, "Bạn đã thử quá nhiều lần. Hãy đợi 15 phút rồi thử lại.")
			return
		}
		if !a.validLogin(username, c.Request.PostForm.Get("password")) {
			render(c, http.StatusUnauthorized, username, next, "Sai tên đăng nhập hoặc mật khẩu.")
			return
		}
		if err := db.WithContext(c.Request.Context()).Where("ip = ?", c.ClientIP()).Delete(&model.LoginAttempt{}).Error; err != nil {
			logger.Warnf("clear login attempts: %v", err)
		}
		a.setCookie(c, a.newSession(time.Now()), int(sessionLifetime.Seconds()))
		c.Redirect(http.StatusSeeOther, next)
	})
	router.POST("/logout", func(c *gin.Context) {
		if !parseWebForm(c) {
			return
		}
		a.setCookie(c, "", -1)
		c.Redirect(http.StatusSeeOther, "/login")
	})
}

// loginBlocked records an attempt before counting, so parallel guesses are all counted.
func loginBlocked(db *gorm.DB, ip string, now time.Time) (bool, error) {
	if err := db.Where("created_at < ?", now.Add(-loginWindow)).Delete(&model.LoginAttempt{}).Error; err != nil {
		return false, err
	}
	if err := db.Create(&model.LoginAttempt{IP: ip, CreatedAt: now}).Error; err != nil {
		return false, err
	}
	var attempts int64
	err := db.Model(&model.LoginAttempt{}).Where("ip = ?", ip).Count(&attempts).Error
	return attempts > loginMaxAttempts, err
}

// safeNext only allows paths on this site.
func safeNext(next string) string {
	target, err := url.Parse(next)
	if err != nil || target.Scheme != "" || target.Host != "" || !strings.HasPrefix(next, "/") ||
		strings.HasPrefix(next, "//") || strings.ContainsAny(next, "\\\r\n\t") {
		return "/"
	}
	return next
}
