package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"

	"github.com/andrewkilp/CSC4330_Project6/packages/go/auth"
	"github.com/andrewkilp/CSC4330_Project6/packages/go/handlers"
	"github.com/andrewkilp/CSC4330_Project6/packages/go/handlers/calls"
	"github.com/andrewkilp/CSC4330_Project6/packages/go/handlers/history"
	"github.com/andrewkilp/CSC4330_Project6/packages/go/handlers/providers"
	"github.com/andrewkilp/CSC4330_Project6/packages/go/handlers/session"
	"github.com/andrewkilp/CSC4330_Project6/packages/go/handlers/summary"
	"github.com/andrewkilp/CSC4330_Project6/packages/go/telephony"
)

func newRouter(environment string) http.Handler {
	h, _ := configuredRouter(environment, nil, "")
	return h
}

func configuredRouter(environment string, store calls.DraftStore, origin string) (http.Handler, error) {
	config, err := startEnvironment()
	if err != nil {
		return nil, err
	}
	return configuredRouterWithStart(environment, store, origin, config)
}

func configuredRouterWithStart(environment string, store calls.DraftStore, origin string, config apiStartConfig) (http.Handler, error) {
	if origin != "" {
		u, err := url.Parse(origin)
		if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") || (u.Scheme != "http" && u.Scheme != "https") || (u.Scheme == "http" && environment != "" && environment != "development") {
			return nil, errors.New("invalid app origin")
		}
		origin = u.Scheme + "://" + u.Host
	}
	if nilStore(store) {
		store = nil
	}
	var startStore telephony.StartStore
	if store != nil {
		startStore, _ = store.(telephony.StartStore)
	}
	starter, err := startService(startStore, config)
	if err != nil {
		return nil, err
	}
	rt := newLiveRuntime()
	starter.WithLive(rt.calls)
	mux := http.NewServeMux()
	mux.Handle("/", handlers.NewRouter())
	providers.Register(mux, providers.New(providers.FromEnv(os.LookupEnv, providers.Implemented{STT: true, LLM: true, TTS: true}), nil))
	sessions := auth.NewSessions()
	session.Register(mux, sessions, environment != "" && environment != "development")
	calls.RegisterDrafts(mux, calls.NewDraftHandler(store, sessions))
	var callStarter calls.CallStarter = starter
	if cs, ok := store.(conversationStore); ok && store != nil {
		// Mock calls play a scripted fictional business (demo placeholder until the
		// real pipeline is mounted), and owners can steer them with instructions.
		callStarter = mockStarter{inner: starter, mock: newMockConversations(cs, rt.publish, rt.calls.End)}
		registerInstructions(mux, cs, sessions.RequireOwner, rt.publish)
	}
	calls.RegisterStart(mux, calls.NewStartHandler(callStarter, sessions))
	var historyStore history.Store
	if hs, ok := store.(history.Store); ok && store != nil {
		historyStore = hs
	}
	if err := history.Register(mux, history.Config{Store: historyStore, RequireOwner: sessions.RequireOwner}); err != nil {
		return nil, err
	}
	keep, err := retentionKeep(os.LookupEnv)
	if err != nil {
		return nil, err
	}
	startRetention(store, keep)
	var summaryStore summary.Store
	if ss, ok := store.(summary.Store); ok && store != nil {
		summaryStore = ss
	}
	if err := summary.Register(mux, summary.Config{Store: summaryStore, RequireOwner: sessions.RequireOwner}); err != nil {
		return nil, err
	}
	if err := registerApprovals(mux, store, sessions, origin, environment == "" || environment == "development", rt.publish); err != nil {
		return nil, err
	}
	if err := registerCallEvents(mux, store, sessions, rt.hub); err != nil {
		return nil, err
	}
	if err := registerTwilioCallbacks(mux, store, config, rt); err != nil {
		return nil, err
	}
	if err := registerCallRuntime(mux, store, sessions, rt, realTelephony(config)); err != nil {
		return nil, err
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		incoming := r.Header.Get("Origin")
		w.Header().Add("Vary", "Origin")
		if (incoming != "" && (origin == "" || incoming != origin)) || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": "invalid_argument", "message": "The request origin is not allowed.", "field": "origin"}})
			return
		}
		if incoming != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		}
		if r.Method == http.MethodOptions && incoming != "" {
			if method := r.Header.Get("Access-Control-Request-Method"); method != "GET" && method != "POST" && method != "DELETE" {
				w.WriteHeader(400)
				return
			}
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Last-Event-ID")
			w.Header().Set("Access-Control-Max-Age", "600")
			w.WriteHeader(204)
			return
		}
		mux.ServeHTTP(w, r)
	}), nil
}
