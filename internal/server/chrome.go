package server

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"html/template"
	"net/http"

	"github.com/markthebault/interplan/internal/session"
)

//go:embed assets/chrome.html
var chromeHTML string

//go:embed assets/chrome.css
var chromeCSS string

//go:embed assets/chrome.js
var chromeJS string

var chromeTemplate = template.Must(template.New("chrome.html").Parse(chromeHTML))

type chromeConfig struct {
	Key                 string `json:"key"`
	BrowserToken        string `json:"browserToken"`
	InitialSessionEnded bool   `json:"initialSessionEnded"`
}

type chromeTemplateData struct {
	File        string
	ArtifactSrc string
	CSS         template.CSS
	JS          template.JS
	ConfigJSON  template.JS
}

func artifactSrcForSession(sess *session.Session) string {
	if sess.BrowserToken != "" {
		return "/artifact/" + sess.Key + "/" + sess.BrowserToken + "/index.html"
	}
	return "/artifact/" + sess.Key + "/index.html"
}

func writeChrome(w http.ResponseWriter, sess *session.Session) {
	cfg := chromeConfig{
		Key:                 sess.Key,
		BrowserToken:        sess.BrowserToken,
		InitialSessionEnded: sess.Status == "ended",
	}
	cfgJSON, err := json.Marshal(cfg)
	if err != nil {
		http.Error(w, "failed to render review chrome", http.StatusInternalServerError)
		return
	}

	data := chromeTemplateData{
		File:        sess.File,
		ArtifactSrc: artifactSrcForSession(sess),
		CSS:         template.CSS(chromeCSS),
		JS:          template.JS(chromeJS),
		ConfigJSON:  template.JS(cfgJSON),
	}

	var buf bytes.Buffer
	if err := chromeTemplate.Execute(&buf, data); err != nil {
		http.Error(w, "failed to render review chrome", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(buf.Bytes())
}
