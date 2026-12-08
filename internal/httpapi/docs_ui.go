package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	apidocs "pinnacle-backend/internal/httpapi/docs"
)

const scalarReferenceHTML = `<!doctype html>
<html lang="en">
  <head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    <title>Pinnacle Backend API Reference</title>
  </head>
  <body>
    <script id="api-reference" data-url="/api/v1/openapi.json"></script>
    <script src="https://cdn.jsdelivr.net/npm/@scalar/api-reference"></script>
  </body>
</html>`

func registerDocumentationRoutes(router *gin.Engine) {
	router.GET("/api/v1/docs", func(c *gin.Context) {
		c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(scalarReferenceHTML))
	})
	router.GET("/api/v1/openapi.json", func(c *gin.Context) {
		c.Data(http.StatusOK, "application/json; charset=utf-8", []byte(apidocs.SwaggerInfo.ReadDoc()))
	})
}
