package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"

	"github.com/appifyhub/agent-cli/internal/api"
	"github.com/appifyhub/agent-cli/internal/testkit"
)

func connectRequest() api.ConnectRequest {
	return api.ConnectRequest{ConnectKey: "K7Q2-M9XA-P3RT", DeviceID: "dev-1", Hostname: "morpheus-mbp", OS: "darwin"}
}

func bodyOf(t *testing.T, r testkit.Request) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal([]byte(r.Body), &body); err != nil {
		t.Fatalf("request body %q: %v", r.Body, err)
	}
	return body
}

func TestConnect(t *testing.T) {
	b := testkit.NewBackend(t)
	b.Handle("POST", "/cli/connect", testkit.ConnectOK(secretToken, expiry, "u1", "Morpheus", 12.5))
	got, err := newClient(b).Connect(t.Context(), connectRequest())
	if err != nil {
		t.Fatal(err)
	}
	if got.Token != secretToken || !got.ExpiresAt.Equal(expiry) || got.UserID != "u1" || got.UserDisplayName != "Morpheus" || got.CreditBalance == nil || *got.CreditBalance != 12.5 {
		t.Errorf("got %+v", got)
	}
	body := bodyOf(t, b.Last(t))
	want := map[string]any{"connect_key": "K7Q2-M9XA-P3RT", "device_id": "dev-1", "hostname": "morpheus-mbp", "os": "darwin"}
	if len(body) != len(want) {
		t.Errorf("body %v must not carry a ttl_as_text without --ttl", body)
	}
	for k, v := range want {
		if body[k] != v {
			t.Errorf("body[%s] = %v, want %v", k, body[k], v)
		}
	}
}

func TestConnectForwardsTheTTLVerbatim(t *testing.T) {
	b := testkit.NewBackend(t)
	b.Handle("POST", "/cli/connect", testkit.ConnectOK(secretToken, expiry, "u1", "Morpheus", 1))
	r := connectRequest()
	r.TTL = "1h30m"
	if _, err := newClient(b).Connect(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	if got := bodyOf(t, b.Last(t))["ttl_as_text"]; got != "1h30m" {
		t.Errorf("ttl_as_text = %v", got)
	}
}

func TestConnectTimestamps(t *testing.T) {
	for ts, want := range map[string]time.Time{
		"2027-02-14T09:21:00Z":        expiry,
		"2027-02-14T10:21:00+01:00":   expiry,
		"2027-02-14T09:21:00.123456Z": expiry.Add(123456 * time.Microsecond),
		"2027-02-14T04:21:00.5-05:00": expiry.Add(500 * time.Millisecond),
	} {
		b := testkit.NewBackend(t)
		b.Handle("POST", "/cli/connect", testkit.JSON(200, map[string]any{"token": "t", "expires_at": ts, "user_id": "u", "user_display_name": "n"}))
		got, err := newClient(b).Connect(t.Context(), connectRequest())
		if err != nil || !got.ExpiresAt.Equal(want) {
			t.Errorf("%s: got %v, %v; want %v", ts, got.ExpiresAt, err, want)
		}
	}
}

func TestConnectRejectsUnusableAnswers(t *testing.T) {
	good := map[string]any{"token": "t", "expires_at": "2027-02-14T09:21:00Z", "user_id": "u", "user_display_name": "n"}
	without := func(key string) map[string]any {
		m := map[string]any{}
		for k, v := range good {
			if k != key {
				m[k] = v
			}
		}
		return m
	}
	with := func(key string, v any) map[string]any {
		m := without(key)
		m[key] = v
		return m
	}
	for name, body := range map[string]any{
		"missing token":   without("token"),
		"empty token":     with("token", ""),
		"null token":      with("token", nil),
		"missing expiry":  without("expires_at"),
		"bad timestamp":   with("expires_at", "tomorrow"),
		"date only":       with("expires_at", "2027-02-14"),
		"unix timestamp":  with("expires_at", 1800000000),
		"missing user id": without("user_id"),
		"missing name":    without("user_display_name"),
		"array":           []any{},
		"string":          "ok",
	} {
		b := testkit.NewBackend(t)
		b.Handle("POST", "/cli/connect", testkit.JSON(200, body))
		_, err := newClient(b).Connect(t.Context(), connectRequest())
		if apiErr := wantKind(t, err, api.KindUnexpected); apiErr.Status != 200 {
			t.Errorf("%s: %+v", name, apiErr)
		}
	}
}

func TestCreditBalanceIsKeptOnlyWhenItIsANumber(t *testing.T) {
	for name, c := range map[string]struct {
		balance any
		want    *float64
	}{
		"float":          {12.75, ptr(12.75)},
		"integer":        {3, ptr(3.0)},
		"zero":           {0, ptr(0.0)},
		"null":           {nil, nil},
		"string":         {"lots", nil},
		"numeric string": {"12", nil},
		"bool":           {true, nil},
		"object":         {map[string]any{"a": 1}, nil},
	} {
		body := map[string]any{"token": "t", "expires_at": "2027-02-14T09:21:00Z", "user_id": "u", "user_display_name": "n", "credit_balance": c.balance}
		b := testkit.NewBackend(t)
		b.Handle("POST", "/cli/connect", testkit.JSON(200, body))
		got, err := newClient(b).Connect(t.Context(), connectRequest())
		if err != nil || (got.CreditBalance == nil) != (c.want == nil) || (c.want != nil && *got.CreditBalance != *c.want) {
			t.Errorf("%s: got %v, %v", name, got.CreditBalance, err)
		}
	}

	b := testkit.NewBackend(t)
	b.Handle("POST", "/cli/connect", testkit.JSON(200, map[string]any{"token": "t", "expires_at": "2027-02-14T09:21:00Z", "user_id": "u", "user_display_name": "n"}))
	if got, err := newClient(b).Connect(t.Context(), connectRequest()); err != nil || got.CreditBalance != nil {
		t.Errorf("absent balance: got %v, %v", got.CreditBalance, err)
	}
}

func TestRevokeAll(t *testing.T) {
	b := testkit.NewBackend(t)
	b.Handle("DELETE", "/cli/user/u1/devices", testkit.JSON(200, map[string]any{"status": "OK"}))
	if err := newClient(b).RevokeAll(t.Context(), secretToken, "u1"); err != nil {
		t.Fatal(err)
	}
	r := b.Last(t)
	if r.Body != "" || r.Header.Get("Authorization") != "Bearer "+secretToken {
		t.Errorf("request %+v", r)
	}
	b.Handle("DELETE", "/cli/user/u1/devices", testkit.Response{Status: 204})
	if err := newClient(b).RevokeAll(t.Context(), secretToken, "u1"); err != nil {
		t.Errorf("any 2xx is success: %v", err)
	}
	for _, oversized := range []bool{false, true} {
		body := unusableBody(`{"status":"OK"}`, oversized)
		requests := 0
		client := api.New(api.Options{BaseURL: "http://backend.test", Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			requests++
			return &http.Response{StatusCode: http.StatusOK, Body: body}, nil
		})})
		if err := client.RevokeAll(t.Context(), secretToken, "u1"); err != nil || requests != 1 || body.closes != 1 {
			t.Errorf("oversized=%v: err %v, requests/closes %d/%d", oversized, err, requests, body.closes)
		}
	}
}

func TestChats(t *testing.T) {
	b := testkit.NewBackend(t)
	b.Handle("GET", "/cli/chats", testkit.JSON(200, []any{
		testkit.ChatJSON("c1", "telegram", ptr("Morpheus"), true),
		testkit.ChatJSON("c2", "whatsapp", nil, false),
		map[string]any{"chat_id": "c3", "platform": "telegram", "title": "Team", "is_private": false, "added_later": []int{1}},
	}))
	got, err := newClient(b).Chats(t.Context(), secretToken)
	if err != nil {
		t.Fatal(err)
	}
	want := []api.Chat{{ID: "c1", Platform: "telegram", Title: "Morpheus", Private: true}, {ID: "c2", Platform: "whatsapp"}, {ID: "c3", Platform: "telegram", Title: "Team"}}
	if len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Errorf("got %+v", got)
	}
}

func TestEmptyChatList(t *testing.T) {
	b := testkit.NewBackend(t)
	b.Handle("GET", "/cli/chats", testkit.JSON(200, []any{}))
	got, err := newClient(b).Chats(t.Context(), secretToken)
	if err != nil || got == nil || len(got) != 0 {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestChatsRejectsUnusableAnswers(t *testing.T) {
	for name, body := range map[string]any{
		"object":           map[string]any{},
		"null":             nil,
		"empty chat id":    []any{testkit.ChatJSON("", "telegram", nil, true)},
		"missing chat id":  []any{map[string]any{"platform": "telegram", "is_private": true}},
		"missing platform": []any{map[string]any{"chat_id": "c1", "is_private": true}},
		"missing privacy":  []any{map[string]any{"chat_id": "c1", "platform": "telegram"}},
		"non-object item":  []any{"c1"},
		"one bad item":     []any{testkit.ChatJSON("c1", "telegram", nil, true), testkit.ChatJSON("", "telegram", nil, true)},
	} {
		b := testkit.NewBackend(t)
		b.Handle("GET", "/cli/chats", testkit.JSON(200, body))
		_, err := newClient(b).Chats(t.Context(), secretToken)
		if apiErr := asError(t, err); apiErr.Kind != api.KindUnexpected {
			t.Errorf("%s: %+v", name, apiErr)
		}
	}
}

func TestNotifyUser(t *testing.T) {
	b := testkit.NewBackend(t)
	b.Handle("POST", "/cli/notify/user/u1", testkit.NotifyOK(testkit.ChatJSON("c1", "whatsapp", ptr("Morpheus"), true), 9.25))
	got, err := newClient(b).NotifyUser(t.Context(), secretToken, "u1", "hi there", "whatsapp")
	if err != nil {
		t.Fatal(err)
	}
	if got.Chat == nil || *got.Chat != (api.Chat{ID: "c1", Platform: "whatsapp", Title: "Morpheus", Private: true}) || got.CreditBalance == nil || *got.CreditBalance != 9.25 {
		t.Errorf("got %+v", got)
	}
	body := bodyOf(t, b.Last(t))
	if body["message"] != "hi there" || body["platform"] != "whatsapp" || len(body) != 2 {
		t.Errorf("body %v", body)
	}
}

func TestNotifyUserWithoutAPlatformSendsNull(t *testing.T) {
	b := testkit.NewBackend(t)
	b.Handle("POST", "/cli/notify/user/u1", testkit.NotifyOK(testkit.ChatJSON("c1", "telegram", nil, true), 1))
	if _, err := newClient(b).NotifyUser(t.Context(), secretToken, "u1", "hi", ""); err != nil {
		t.Fatal(err)
	}
	body := bodyOf(t, b.Last(t))
	if value, present := body["platform"]; !present || value != nil {
		t.Errorf("platform must be an explicit null: %v", body)
	}
}

func TestNotifyChat(t *testing.T) {
	b := testkit.NewBackend(t)
	b.Handle("POST", "/cli/notify/chat/c1", testkit.NotifyOK(testkit.ChatJSON("c1", "telegram", ptr("Team"), false), 2))
	got, err := newClient(b).NotifyChat(t.Context(), secretToken, "c1", "deploy done")
	if err != nil || got.Chat == nil || got.Chat.ID != "c1" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if body := bodyOf(t, b.Last(t)); len(body) != 1 || body["message"] != "deploy done" {
		t.Errorf("body %v", body)
	}
}

func TestChatIDIsEscapedInThePath(t *testing.T) {
	b := testkit.NewBackend(t)
	b.Handle("POST", "/cli/notify/chat/../x", testkit.Response{Status: 200})
	_, _ = newClient(b).NotifyChat(t.Context(), secretToken, "../x?y=1", "hi")
	r := b.Last(t)
	if r.RawQuery != "" || r.Path != "/cli/notify/chat/../x?y=1" {
		t.Errorf("path %q query %q", r.Path, r.RawQuery)
	}
}

func TestNotifySuccessNeverFailsOnItsBody(t *testing.T) {
	for name, resp := range map[string]testkit.Response{
		"empty body":       {Status: 200},
		"empty object":     testkit.JSON(200, map[string]any{}),
		"204":              {Status: 204},
		"not json":         testkit.Text(200, "sent"),
		"array":            testkit.JSON(200, []any{}),
		"chat without id":  testkit.JSON(200, map[string]any{"platform": "telegram", "is_private": true}),
		"unusable balance": testkit.JSON(200, map[string]any{"credit_balance": "lots"}),
	} {
		b := testkit.NewBackend(t)
		b.Handle("POST", "/cli/notify/user/u1", resp)
		got, err := newClient(b).NotifyUser(t.Context(), secretToken, "u1", "hi", "")
		if err != nil || got.Chat != nil || got.CreditBalance != nil {
			t.Errorf("%s: got %+v, %v", name, got, err)
		}
	}
	for _, oversized := range []bool{false, true} {
		for _, chat := range []bool{false, true} {
			body := unusableBody(`{"chat_id":"c1","platform":"telegram","is_private":true,"credit_balance":1}`, oversized)
			requests, hooks := 0, 0
			client := api.New(api.Options{
				BaseURL: "http://backend.test",
				Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
					requests++
					return &http.Response{StatusCode: http.StatusAccepted, Body: body}, nil
				}),
				OnError: func(int, int) { hooks++ },
			})
			var got api.Delivery
			var err error
			if chat {
				got, err = client.NotifyChat(t.Context(), secretToken, "c1", "hi")
			} else {
				got, err = client.NotifyUser(t.Context(), secretToken, "u1", "hi", "")
			}
			if err != nil || got.Chat != nil || got.CreditBalance != nil || requests != 1 || hooks != 0 || body.closes != 1 {
				t.Errorf("chat=%v oversized=%v: delivery %#v, err %v, requests/hooks/closes %d/%d/%d", chat, oversized, got, err, requests, hooks, body.closes)
			}
		}
	}
}

func TestNotifyErrorsAreClassified(t *testing.T) {
	b := testkit.NewBackend(t)
	b.Handle("POST", "/cli/notify/user/u1", testkit.Err(422, 1034, "Not enough credits"))
	_, err := newClient(b).NotifyUser(t.Context(), secretToken, "u1", "hi", "")
	_ = wantKind(t, err, api.KindInsufficientCredits)
}

func TestNotifyMultipartContract(t *testing.T) {
	for _, tc := range []struct {
		name, route string
		fields      [][3]string
	}{
		{"private", "/cli/notify/user/u%2F%3F", [][3]string{{"message", "", "caption"}, {"platform", "", "whatsapp"}}},
		{"chat", "/cli/notify/chat/c%2F%3F", [][3]string{{"message", "", "caption"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first, second := filepath.Join("local", "a.png"), filepath.Join("local", "b, revised.pdf")
			data := map[string]string{first: "\x00one", second: "two\xff"}
			want := append(tc.fields, [3]string{"attachments", "a.png", data[first]}, [3]string{"attachments", "b, revised.pdf", data[second]})
			var hits atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				if r.Method != http.MethodPost || r.URL.EscapedPath() != tc.route || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "Bearer "+secretToken {
					t.Errorf("unexpected route or credentials: %s %s", r.Method, r.URL)
				}
				form, err := r.MultipartReader()
				if err != nil {
					t.Error(err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				var got [][3]string
				for {
					part, err := form.NextPart()
					if errors.Is(err, io.EOF) {
						break
					}
					if err != nil {
						t.Error(err)
						break
					}
					bytes, err := io.ReadAll(part)
					if err != nil {
						t.Error(err)
					}
					disposition, params, err := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
					if err != nil || disposition != "form-data" {
						t.Errorf("invalid multipart disposition: %q, %v", disposition, err)
					}
					got = append(got, [3]string{params["name"], params["filename"], string(bytes)})
				}
				if !slices.Equal(got, want) {
					t.Errorf("multipart parts = %q, want %q", got, want)
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			defer server.Close()
			client := api.New(api.Options{BaseURL: server.URL, Transport: server.Client().Transport})
			batch := api.AttachmentBatch{Paths: []string{first, second}, Open: func(path string) (io.ReadCloser, error) {
				return io.NopCloser(strings.NewReader(data[path])), nil
			}}
			var err error
			if tc.name == "private" {
				_, err = client.NotifyUserWithAttachments(t.Context(), secretToken, "u/?", "caption", "whatsapp", batch)
			} else {
				_, err = client.NotifyChatWithAttachments(t.Context(), secretToken, "c/?", "caption", batch)
			}
			if err != nil || hits.Load() != 1 {
				t.Fatalf("send = %v; requests = %d", err, hits.Load())
			}
		})
	}
}

func TestNotifyMultipartInterruptions(t *testing.T) {
	for _, scenario := range []string{"cancelled", "input read failure", "early rejection", "lost response", "unreadable success"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			readErr := errors.New("input failed")
			var reader io.Reader = strings.NewReader(strings.Repeat("x", 64*1024))
			if scenario == "input read failure" {
				reader = iotest.ErrReader(readErr)
			}
			file := &trackedResponseBody{Reader: reader}
			opens, hits := 0, 0
			batch := api.AttachmentBatch{Paths: []string{"a.png"}, Open: func(string) (io.ReadCloser, error) {
				opens++
				return file, nil
			}}
			unreadable := unusableBody(`{"credit_balance":1}`, false)
			client := api.New(api.Options{
				BaseURL: "http://backend.test",
				Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
					hits++
					if scenario == "cancelled" || scenario == "early rejection" {
						form, err := req.MultipartReader()
						if err != nil {
							t.Fatal(err)
						}
						if _, err := form.NextPart(); err != nil {
							t.Fatal(err)
						}
						part, err := form.NextPart()
						if err != nil {
							t.Fatal(err)
						}
						var firstByte [1]byte
						if _, err := io.ReadFull(part, firstByte[:]); err != nil {
							t.Fatal(err)
						}
						if scenario == "cancelled" {
							cancel()
							return nil, req.Context().Err()
						}
						return &http.Response{StatusCode: http.StatusTooManyRequests, Body: io.NopCloser(strings.NewReader(""))}, nil
					}
					if _, err := io.Copy(io.Discard, req.Body); err != nil {
						return nil, err
					}
					if scenario == "lost response" {
						return nil, io.ErrUnexpectedEOF
					}
					return &http.Response{StatusCode: http.StatusAccepted, Body: unreadable}, nil
				}),
			})
			got, err := client.NotifyChatWithAttachments(ctx, secretToken, "c1", "caption", batch)
			switch scenario {
			case "cancelled":
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			case "input read failure":
				var inputErr *api.AttachmentReadError
				if !errors.Is(err, readErr) || !errors.As(err, &inputErr) || inputErr.Path != "a.png" {
					t.Fatalf("missing local read failure: %v", err)
				}
			case "early rejection":
				_ = wantKind(t, err, api.KindRateLimited)
			case "lost response":
				failure := wantKind(t, err, api.KindUnreachable)
				if failure.Status != 0 {
					t.Fatal("a lost response cannot establish delivery progress")
				}
			case "unreadable success":
				if err != nil || got.CreditBalance != nil || got.Chat != nil || unreadable.closes != 1 {
					t.Fatalf("delivery = %+v, %v; response closes = %d", got, err, unreadable.closes)
				}
			}
			if hits != 1 || opens != 1 || file.closes != 1 {
				t.Fatalf("requests = %d, input opens/closes = %d/%d", hits, opens, file.closes)
			}
		})
	}
}
