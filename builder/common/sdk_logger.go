package common

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/outscale/goutils/sdk/sanitize"
)

type Logger struct {
	sanitize bool
}

func newLogger(sanitize bool) *Logger {
	return &Logger{
		sanitize: sanitize,
	}
}

func (l *Logger) RequestHttp(_ context.Context, req *http.Request) {
	body := ""

	if req.GetBody != nil {
		var bodyReader io.ReadCloser
		var err error

		if l.sanitize {
			req = sanitize.HTTPRequest(req)
			bodyReader = req.Body
		} else {
			bodyReader, err = req.GetBody()
		}

		if err == nil && bodyReader != nil {
			bodyBytes, readErr := io.ReadAll(bodyReader)
			defer bodyReader.Close() //nolint:errcheck

			if readErr == nil && len(bodyBytes) > 0 {
				body = prettyJSON(bodyBytes)
			}
		}
	}

	log.Print(l.format("[DEBUG] SDK HTTP request", req.Method, req.URL.String(), body, "", ""))
}

func (l *Logger) ResponseHttp(_ context.Context, resp *http.Response, d time.Duration) {
	if l.sanitize {
		resp = sanitize.HTTPResponse(resp)
	}
	defer resp.Body.Close() //nolint:errcheck

	bodyBytes, _ := io.ReadAll(resp.Body)
	resp.Body = io.NopCloser(bytes.NewBuffer(bodyBytes))

	body := ""
	if len(bodyBytes) > 0 {
		body = prettyJSON(bodyBytes)
	}

	log.Print(l.format("[DEBUG] SDK HTTP response", resp.Request.Method, resp.Request.URL.String(), body, resp.Status, d.String()))
}

func (l *Logger) format(title, method, url, body, status, duration string) string {
	var msg strings.Builder
	msg.WriteString(title + ":\n")
	msg.WriteString("  | " + method + " " + url + "\n")
	if status != "" {
		msg.WriteString("  | Status: " + status + " (" + duration + ")\n")
	}

	if body != "" {
		msg.WriteString("  |\n")
		for line := range strings.SplitSeq(body, "\n") {
			msg.WriteString("  | " + line + "\n")
		}
	} else {
		msg.WriteString("\n")
	}
	msg.WriteString("\n")

	return msg.String()
}

func (l *Logger) Request(_ context.Context, req any) {
	// PACKER_LOGS cannot filter debugging level, so we only log the http req/resp and error
}

func (l *Logger) Response(_ context.Context, resp any) {
	// PACKER_LOGS cannot filter debugging level, so we only log the http req/resp and error
}

func (l *Logger) Error(_ context.Context, err error) {
	errMsg := err.Error()
	if l.sanitize {
		errMsg = sanitize.String(errMsg)
	}

	log.Printf("[ERROR] SDK error: %s", errMsg)
}

func prettyJSON(body []byte) string {
	var value any
	if err := json.Unmarshal(body, &value); err != nil {
		return string(body)
	}

	formatted, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return string(body)
	}

	return string(formatted)
}
