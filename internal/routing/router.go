package routing

import (
	"fmt"
	"os"

	"github.com/HugManh/cronjob/pkg/logger"
	"github.com/gin-gonic/gin"
)

type BaseRouter interface {
	GetEngine() *gin.Engine
	Start(ip string, port uint16)
}

type Router interface {
	BaseRouter
	LoadControllers(*ServerData)
}

type router struct {
	engine *gin.Engine
}

// NewRouter creates the router. clientIPHeader names the header in which a hosting
// platform reports the client address, and is empty when clients connect directly.
func NewRouter(mode, clientIPHeader string) Router {
	gin.SetMode(mode)
	eng := gin.Default()
	// Other forwarding headers can be forged to avoid the login limit.
	_ = eng.SetTrustedProxies(nil)
	eng.TrustedPlatform = clientIPHeader
	r := router{
		engine: eng,
	}
	return &r
}

func (r *router) LoadControllers(server *ServerData) {
	r.engine.Use(func(c *gin.Context) {
		logger.Infof("[ACCESS] Request >> %s %s", c.Request.Method, c.Request.URL.Path)
		c.Next()
	})
	if server.Auth != nil {
		r.engine.Use(server.Auth.Require)
	}
	server.Router = r.engine
	if err := registerRoutes(server); err != nil {
		logger.Errorf("registering routes: %v", err)
		os.Exit(1)
	}
}

func (r *router) GetEngine() *gin.Engine {
	return r.engine
}

func (r *router) Start(ip string, port uint16) {
	address := fmt.Sprintf("%s:%d", ip, port)
	if err := r.engine.Run(address); err != nil {
		logger.Fatalf("serving %s: %v", address, err)
	}
}
