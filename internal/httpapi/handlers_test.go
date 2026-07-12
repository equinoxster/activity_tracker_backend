package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"training-calculator-backup/internal/auth"
	"training-calculator-backup/internal/model"
	"training-calculator-backup/internal/store"
)

// fakeStore is an in-memory dataset Store recording the userID of each call.
type fakeStore struct {
	err        error
	lastUserID int64
	datasets   map[int64]model.Dataset
}

func newFakeStore() *fakeStore { return &fakeStore{datasets: map[int64]model.Dataset{}} }

func (f *fakeStore) UpsertMoves(_ context.Context, userID int64, m []model.Move) error {
	f.lastUserID = userID
	return f.err
}

func (f *fakeStore) UpsertWorkout(_ context.Context, userID int64, w model.Workout) error {
	f.lastUserID = userID
	ds := f.datasets[userID]
	ds.Workouts = append(ds.Workouts, w)
	f.datasets[userID] = ds
	return f.err
}

func (f *fakeStore) UpsertHiitWorkout(_ context.Context, userID int64, w model.HiitWorkout) error {
	f.lastUserID = userID
	return f.err
}

func (f *fakeStore) UpsertDataset(_ context.Context, userID int64, ds model.Dataset) error {
	f.lastUserID = userID
	f.datasets[userID] = ds
	return f.err
}

func (f *fakeStore) LoadDataset(_ context.Context, userID int64) (model.Dataset, error) {
	f.lastUserID = userID
	ds, ok := f.datasets[userID]
	if !ok {
		return model.NewEmptyDataset(), f.err
	}
	return ds, f.err
}

func (f *fakeStore) Ping(_ context.Context) error { return f.err }

// fakePhotos is an in-memory PhotoStore.
type fakePhotos struct {
	nextID int64
	rows   map[int64]store.Photo
	owner  map[int64]int64
}

func newFakePhotos() *fakePhotos {
	return &fakePhotos{rows: map[int64]store.Photo{}, owner: map[int64]int64{}}
}

func (f *fakePhotos) CreatePhoto(_ context.Context, userID, takenAt int64, filePath string, sizeBytes int64) (store.Photo, error) {
	f.nextID++
	p := store.Photo{ID: f.nextID, TakenAt: takenAt, FilePath: filePath, SizeBytes: sizeBytes}
	f.rows[p.ID] = p
	f.owner[p.ID] = userID
	return p, nil
}

func (f *fakePhotos) ListPhotos(_ context.Context, userID int64) ([]store.Photo, error) {
	out := []store.Photo{}
	for id, p := range f.rows {
		if f.owner[id] == userID {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TakenAt > out[j].TakenAt })
	return out, nil
}

func (f *fakePhotos) GetPhoto(_ context.Context, userID, id int64) (*store.Photo, error) {
	p, ok := f.rows[id]
	if !ok || f.owner[id] != userID {
		return nil, nil
	}
	return &p, nil
}

func (f *fakePhotos) DeletePhoto(_ context.Context, userID, id int64) (*store.Photo, error) {
	p, ok := f.rows[id]
	if !ok || f.owner[id] != userID {
		return nil, nil
	}
	delete(f.rows, id)
	delete(f.owner, id)
	return &p, nil
}

// fakeUsers is an in-memory UserStore.
type fakeUsers struct {
	nextID int64
	users  map[int64]*store.User
	hashes map[int64]string
	tokens map[string]int64 // tokenHash -> userID
}

func newFakeUsers() *fakeUsers {
	return &fakeUsers{nextID: 1, users: map[int64]*store.User{}, hashes: map[int64]string{}, tokens: map[string]int64{}}
}

func (f *fakeUsers) CreateUser(_ context.Context, username, passwordHash, role string) (store.User, error) {
	for _, u := range f.users {
		if u.Username == username {
			return store.User{}, store.ErrUsernameTaken
		}
	}
	u := store.User{ID: f.nextID, Username: username, Role: role}
	f.users[u.ID] = &u
	f.hashes[u.ID] = passwordHash
	f.nextID++
	return u, nil
}

func (f *fakeUsers) GetUserByUsername(_ context.Context, username string) (*store.User, string, error) {
	for _, u := range f.users {
		if u.Username == username {
			copyU := *u
			return &copyU, f.hashes[u.ID], nil
		}
	}
	return nil, "", nil
}

func (f *fakeUsers) GetUserByID(_ context.Context, id int64) (*store.User, error) {
	u, ok := f.users[id]
	if !ok {
		return nil, nil
	}
	copyU := *u
	return &copyU, nil
}

func (f *fakeUsers) ListUsers(_ context.Context) ([]store.User, error) {
	out := []store.User{}
	for _, u := range f.users {
		out = append(out, *u)
	}
	return out, nil
}

func (f *fakeUsers) UpdateUser(_ context.Context, id int64, passwordHash *string, role *string, disabled *bool) error {
	u, ok := f.users[id]
	if !ok {
		return nil
	}
	if passwordHash != nil {
		f.hashes[id] = *passwordHash
	}
	if role != nil {
		u.Role = *role
	}
	if disabled != nil {
		u.Disabled = *disabled
		if *disabled {
			for th, uid := range f.tokens {
				if uid == id {
					delete(f.tokens, th)
				}
			}
		}
	}
	return nil
}

func (f *fakeUsers) DeleteUser(_ context.Context, id int64) error {
	delete(f.users, id)
	delete(f.hashes, id)
	for th, uid := range f.tokens {
		if uid == id {
			delete(f.tokens, th)
		}
	}
	return nil
}

func (f *fakeUsers) CountAdmins(_ context.Context) (int, error) {
	n := 0
	for _, u := range f.users {
		if u.Role == "admin" && !u.Disabled {
			n++
		}
	}
	return n, nil
}

func (f *fakeUsers) CreateToken(_ context.Context, tokenHash string, userID int64) error {
	f.tokens[tokenHash] = userID
	return nil
}

func (f *fakeUsers) ResolveToken(_ context.Context, tokenHash string) (*store.User, error) {
	id, ok := f.tokens[tokenHash]
	if !ok {
		return nil, nil
	}
	u, ok := f.users[id]
	if !ok || u.Disabled {
		return nil, nil
	}
	copyU := *u
	return &copyU, nil
}

func (f *fakeUsers) RecordLoginAttempt(_ context.Context, _, _ string, _ bool) error { return nil }

func (f *fakeUsers) ListLoginAttempts(_ context.Context, _ int) ([]store.LoginAttempt, error) {
	return []store.LoginAttempt{}, nil
}

func (f *fakeUsers) DeleteToken(_ context.Context, tokenHash string) error {
	delete(f.tokens, tokenHash)
	return nil
}

// --- helpers ---

type testEnv struct {
	srv       *httptest.Server
	store     *fakeStore
	users     *fakeUsers
	photos    *fakePhotos
	photosDir string
}

func newTestEnv(t *testing.T, staticDir string) *testEnv {
	t.Helper()
	fs := newFakeStore()
	fu := newFakeUsers()
	fp := newFakePhotos()
	photosDir := t.TempDir()
	srv := httptest.NewServer(NewRouter(fs, fu, fp, photosDir, staticDir, 1<<20, false))
	t.Cleanup(srv.Close)
	return &testEnv{srv: srv, store: fs, users: fu, photos: fp, photosDir: photosDir}
}

func (e *testEnv) addUser(t *testing.T, username, password, role string) store.User {
	t.Helper()
	hash, err := auth.HashPassword(password)
	require.NoError(t, err)
	u, err := e.users.CreateUser(context.Background(), username, hash, role)
	require.NoError(t, err)
	return u
}

func (e *testEnv) login(t *testing.T, username, password string) string {
	t.Helper()
	resp := e.request(t, http.MethodPost, "/api/auth/login", "",
		`{"username":"`+username+`","password":"`+password+`"}`)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var body map[string]string
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	require.NotEmpty(t, body["token"])
	return body["token"]
}

func (e *testEnv) request(t *testing.T, method, path, token, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, e.srv.URL+path, bytes.NewBufferString(body))
	require.NoError(t, err)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	return resp
}

// --- tests ---

func TestAuth_LoginLogoutMe(t *testing.T) {
	env := newTestEnv(t, "")
	env.addUser(t, "okko", "hunter2", "admin")

	// Wrong password.
	resp := env.request(t, http.MethodPost, "/api/auth/login", "", `{"username":"okko","password":"nope"}`)
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	resp.Body.Close()

	token := env.login(t, "okko", "hunter2")

	resp = env.request(t, http.MethodGet, "/api/auth/me", token, "")
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var me map[string]string
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&me))
	resp.Body.Close()
	require.Equal(t, "okko", me["username"])
	require.Equal(t, "admin", me["role"])

	resp = env.request(t, http.MethodPost, "/api/auth/logout", token, "")
	require.Equal(t, http.StatusOK, resp.StatusCode)
	resp.Body.Close()

	// Token revoked.
	resp = env.request(t, http.MethodGet, "/api/auth/me", token, "")
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	resp.Body.Close()
}

func TestAuth_401Matrix(t *testing.T) {
	env := newTestEnv(t, "")
	env.addUser(t, "okko", "pw", "user")
	token := env.login(t, "okko", "pw")

	for _, tc := range []struct {
		name  string
		token string
	}{
		{"missing", ""},
		{"garbage", "not-a-token"},
	} {
		resp := env.request(t, http.MethodGet, "/api/sync", tc.token, "")
		require.Equal(t, http.StatusUnauthorized, resp.StatusCode, tc.name)
		resp.Body.Close()
	}

	// Disabled user's valid token stops working.
	u, _, err := env.users.GetUserByUsername(context.Background(), "okko")
	require.NoError(t, err)
	disabled := true
	require.NoError(t, env.users.UpdateUser(context.Background(), u.ID, nil, nil, &disabled))
	resp := env.request(t, http.MethodGet, "/api/sync", token, "")
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	resp.Body.Close()
}

func TestSync_ScopedToAuthenticatedUser(t *testing.T) {
	env := newTestEnv(t, "")
	env.addUser(t, "a", "pw", "user")
	tokenA := env.login(t, "a", "pw")

	resp := env.request(t, http.MethodPost, "/api/workouts",
		tokenA, `{"type":"standard","started_at":1000,"updated_at":1}`)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	resp.Body.Close()

	u, _, err := env.users.GetUserByUsername(context.Background(), "a")
	require.NoError(t, err)
	require.Equal(t, u.ID, env.store.lastUserID)
}

func TestAdmin_RequiresAdminRole(t *testing.T) {
	env := newTestEnv(t, "")
	env.addUser(t, "pleb", "pw", "user")
	token := env.login(t, "pleb", "pw")

	resp := env.request(t, http.MethodGet, "/api/admin/users", token, "")
	require.Equal(t, http.StatusForbidden, resp.StatusCode)
	resp.Body.Close()
}

func TestAdmin_UserCrudAndProtections(t *testing.T) {
	env := newTestEnv(t, "")
	admin := env.addUser(t, "boss", "pw", "admin")
	token := env.login(t, "boss", "pw")

	// Create.
	resp := env.request(t, http.MethodPost, "/api/admin/users", token,
		`{"username":"newbie","password":"secret","role":"user"}`)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	resp.Body.Close()

	// Duplicate -> 409.
	resp = env.request(t, http.MethodPost, "/api/admin/users", token,
		`{"username":"newbie","password":"secret","role":"user"}`)
	require.Equal(t, http.StatusConflict, resp.StatusCode)
	resp.Body.Close()

	// Bad role -> 400.
	resp = env.request(t, http.MethodPost, "/api/admin/users", token,
		`{"username":"x","password":"y","role":"root"}`)
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)
	resp.Body.Close()

	// The new user can log in after a password reset.
	newbie, _, err := env.users.GetUserByUsername(context.Background(), "newbie")
	require.NoError(t, err)
	resp = env.request(t, http.MethodPatch, "/api/admin/users/"+strconv.FormatInt(newbie.ID, 10), token, `{"password":"reset1"}`)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	resp.Body.Close()
	env.login(t, "newbie", "reset1")

	// Self-delete -> 400.
	resp = env.request(t, http.MethodDelete, "/api/admin/users/"+strconv.FormatInt(admin.ID, 10), token, "")
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)
	resp.Body.Close()

	// Demoting yourself as the last admin -> 400.
	resp = env.request(t, http.MethodPatch, "/api/admin/users/"+strconv.FormatInt(admin.ID, 10), token, `{"role":"user"}`)
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)
	resp.Body.Close()

	// Delete the other user works.
	resp = env.request(t, http.MethodDelete, "/api/admin/users/"+strconv.FormatInt(newbie.ID, 10), token, "")
	require.Equal(t, http.StatusOK, resp.StatusCode)
	resp.Body.Close()
}

func TestStatic_SpaFallbackAndApi404(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "index.html"), []byte("<h1>app</h1>"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "asset.js"), []byte("js"), 0o644))
	env := newTestEnv(t, dir)

	get := func(path string) (int, string) {
		resp, err := http.Get(env.srv.URL + path)
		require.NoError(t, err)
		defer resp.Body.Close()
		buf := new(bytes.Buffer)
		_, _ = buf.ReadFrom(resp.Body)
		return resp.StatusCode, buf.String()
	}

	code, body := get("/asset.js")
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, "js", body)

	code, body = get("/history/2026")
	require.Equal(t, http.StatusOK, code)
	require.Contains(t, body, "app")

	// Unknown API paths hit the auth wall, never the SPA.
	resp, err := http.Get(env.srv.URL + "/api/nope")
	require.NoError(t, err)
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	resp.Body.Close()
}

func TestHealth_OpenAndStoreBacked(t *testing.T) {
	env := newTestEnv(t, "")
	resp, err := http.Get(env.srv.URL + "/api/health")
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	resp.Body.Close()

	env.store.err = context.DeadlineExceeded
	resp, err = http.Get(env.srv.URL + "/api/health")
	require.NoError(t, err)
	require.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
	resp.Body.Close()
}

func TestAdmin_GetUserDataReadOnly(t *testing.T) {
	env := newTestEnv(t, "")
	env.addUser(t, "boss", "pw", "admin")
	target := env.addUser(t, "athlete", "pw", "user")
	adminToken := env.login(t, "boss", "pw")
	athleteToken := env.login(t, "athlete", "pw")

	// Athlete logs a workout.
	resp := env.request(t, http.MethodPost, "/api/workouts",
		athleteToken, `{"type":"standard","started_at":1000,"updated_at":1}`)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	resp.Body.Close()

	// Admin browses it.
	resp = env.request(t, http.MethodGet, "/api/admin/users/"+strconv.FormatInt(target.ID, 10)+"/sync", adminToken, "")
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var ds model.Dataset
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&ds))
	resp.Body.Close()
	require.Len(t, ds.Workouts, 1)

	// Unknown user -> 404.
	resp = env.request(t, http.MethodGet, "/api/admin/users/9999/sync", adminToken, "")
	require.Equal(t, http.StatusNotFound, resp.StatusCode)
	resp.Body.Close()

	// Non-admin -> 403.
	resp = env.request(t, http.MethodGet, "/api/admin/users/"+strconv.FormatInt(target.ID, 10)+"/sync", athleteToken, "")
	require.Equal(t, http.StatusForbidden, resp.StatusCode)
	resp.Body.Close()
}

func (e *testEnv) uploadPhoto(t *testing.T, token, takenAt, filename string, content []byte) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if takenAt != "" {
		require.NoError(t, mw.WriteField("taken_at", takenAt))
	}
	fw, err := mw.CreateFormFile("file", filename)
	require.NoError(t, err)
	_, err = fw.Write(content)
	require.NoError(t, err)
	require.NoError(t, mw.Close())
	req, err := http.NewRequest(http.MethodPost, e.srv.URL+"/api/photos", &buf)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	return resp
}

func testJpegBytes(padding int) []byte {
	b := append([]byte{0xff, 0xd8, 0xff, 0xe0}, make([]byte, padding)...)
	return append(b, 0xff, 0xd9)
}

func TestPhotos_UploadListFetchDelete(t *testing.T) {
	env := newTestEnv(t, "")
	owner := env.addUser(t, "pia", "pw", "user")
	token := env.login(t, "pia", "pw")
	jpeg := testJpegBytes(64)

	resp := env.uploadPhoto(t, token, "1720000000000", "a.jpg", jpeg)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var created store.Photo
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&created))
	resp.Body.Close()
	require.Equal(t, int64(1720000000000), created.TakenAt)
	require.Equal(t, int64(len(jpeg)), created.SizeBytes)

	resp = env.request(t, http.MethodGet, "/api/photos", token, "")
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var listed []store.Photo
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&listed))
	resp.Body.Close()
	require.Len(t, listed, 1)

	resp = env.request(t, http.MethodGet, fmt.Sprintf("/api/photos/%d", created.ID), token, "")
	require.Equal(t, http.StatusOK, resp.StatusCode)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	resp.Body.Close()
	require.Equal(t, jpeg, body)

	// Another user sees 404, never 403 — existence itself is private.
	env.addUser(t, "eve", "pw", "user")
	eveToken := env.login(t, "eve", "pw")
	resp = env.request(t, http.MethodGet, fmt.Sprintf("/api/photos/%d", created.ID), eveToken, "")
	require.Equal(t, http.StatusNotFound, resp.StatusCode)
	resp.Body.Close()
	resp = env.request(t, http.MethodDelete, fmt.Sprintf("/api/photos/%d", created.ID), eveToken, "")
	require.Equal(t, http.StatusNotFound, resp.StatusCode)
	resp.Body.Close()

	resp = env.request(t, http.MethodDelete, fmt.Sprintf("/api/photos/%d", created.ID), token, "")
	require.Equal(t, http.StatusOK, resp.StatusCode)
	resp.Body.Close()
	entries, err := os.ReadDir(filepath.Join(env.photosDir, strconv.FormatInt(owner.ID, 10)))
	require.NoError(t, err)
	require.Empty(t, entries)
}

func TestPhotos_RejectsBadUploads(t *testing.T) {
	env := newTestEnv(t, "")
	env.addUser(t, "pia2", "pw", "user")
	token := env.login(t, "pia2", "pw")

	png := append([]byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}, make([]byte, 32)...)
	resp := env.uploadPhoto(t, token, "1720000000000", "a.png", png)
	require.Equal(t, http.StatusUnsupportedMediaType, resp.StatusCode)
	resp.Body.Close()

	resp = env.uploadPhoto(t, token, "", "a.jpg", testJpegBytes(16))
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)
	resp.Body.Close()

	resp = env.uploadPhoto(t, token, "1720000000000", "big.jpg", testJpegBytes(12<<20))
	require.Equal(t, http.StatusRequestEntityTooLarge, resp.StatusCode)
	resp.Body.Close()
}

func TestAdminDeleteUser_RemovesPhotoDir(t *testing.T) {
	env := newTestEnv(t, "")
	env.addUser(t, "boss", "pw", "admin")
	adminToken := env.login(t, "boss", "pw")
	victim := env.addUser(t, "victim", "pw", "user")
	victimToken := env.login(t, "victim", "pw")

	resp := env.uploadPhoto(t, victimToken, "1720000000000", "a.jpg", testJpegBytes(16))
	require.Equal(t, http.StatusOK, resp.StatusCode)
	resp.Body.Close()
	dir := filepath.Join(env.photosDir, strconv.FormatInt(victim.ID, 10))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1)

	resp = env.request(t, http.MethodDelete, fmt.Sprintf("/api/admin/users/%d", victim.ID), adminToken, "")
	require.Equal(t, http.StatusOK, resp.StatusCode)
	resp.Body.Close()
	_, err = os.Stat(dir)
	require.True(t, os.IsNotExist(err))
}
