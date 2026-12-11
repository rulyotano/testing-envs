package presentation

import (
	_ "embed"
	"log/slog"
	"net/http"
)

// OpenAPISpec is the API description, written by hand. A test checks it against the router.
//
//go:embed openapi.yaml
var OpenAPISpec []byte

func openAPI(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/yaml")
	if _, err := w.Write(OpenAPISpec); err != nil {
		slog.Debug("writing response", "error", err)
	}
}

const docsPage = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Testing environments API</title>
  <link rel="stylesheet" href="https://unpkg.com/swagger-ui-dist@5.17.14/swagger-ui.css">
</head>
<body>
  <div id="ui"></div>
  <script src="https://unpkg.com/swagger-ui-dist@5.17.14/swagger-ui-bundle.js" crossorigin></script>
  <script>
    SwaggerUIBundle({ url: "openapi.yaml", dom_id: "#ui", persistAuthorization: true });
  </script>
</body>
</html>
`

func docs(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if _, err := w.Write([]byte(docsPage)); err != nil {
		slog.Debug("writing response", "error", err)
	}
}
