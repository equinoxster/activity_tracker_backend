package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type deadlineRecorder struct {
	*httptest.ResponseRecorder
	read, write time.Time
}

func (w *deadlineRecorder) SetReadDeadline(t time.Time) error  { w.read = t; return nil }
func (w *deadlineRecorder) SetWriteDeadline(t time.Time) error { w.write = t; return nil }

func TestSyncDeadlinesOnlyAfterAuthentication(t *testing.T) {
	env := newTestEnv(t, "")
	env.addUser(t, "tester", "password", "user")
	token := env.login(t, "tester", "password")
	request := func(method, bearer string) *deadlineRecorder {
		w := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
		r := httptest.NewRequest(method, "/api/sync", strings.NewReader("{}"))
		if bearer != "" {
			r.Header.Set("Authorization", "Bearer "+bearer)
		}
		env.srv.Config.Handler.ServeHTTP(w, r)
		return w
	}
	denied := request(http.MethodPost, "")
	require.Equal(t, http.StatusUnauthorized, denied.Code)
	require.True(t, denied.read.IsZero() && denied.write.IsZero())
	earliest := time.Now().Add(119 * time.Second)
	post := request(http.MethodPost, token)
	require.Equal(t, http.StatusOK, post.Code)
	require.True(t, post.read.After(earliest))
	require.True(t, post.write.After(post.read))
	get := request(http.MethodGet, token)
	require.Equal(t, http.StatusOK, get.Code)
	require.True(t, get.read.IsZero() && get.write.After(earliest))
}
