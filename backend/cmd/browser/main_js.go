//go:build js && wasm

package main

import (
	"cloudguard/internal/api"
	"cloudguard/internal/core"
	"cloudguard/internal/demo"
	"cloudguard/internal/events"
	"cloudguard/internal/store"
	"context"
	"net/http/httptest"
	"strings"
	"syscall/js"
)

func main() {
	ctx := context.Background()
	s := store.NewMemory()
	e := core.New(s)
	q := events.NewLocal(ctx, events.Handler(e))
	for _, a := range []string{demo.Main, demo.Other} {
		if err := demo.Seed(ctx, s, q, a); err != nil {
			panic(err)
		}
	}
	go demo.Run(ctx, e, demo.Main, demo.Other)
	handler := api.API{Engine: e, Auth: api.LocalAuth, Queue: q}
	js.Global().Set("cloudGuard", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) != 3 {
			return nil
		}
		body := args[2].String()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		req := httptest.NewRequest(method, "http://localhost/api/"+args[1].String(), strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer demo-"+args[0].String())
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		return map[string]any{"status": res.Code, "body": res.Body.String()}
	}))
	select {}
}
