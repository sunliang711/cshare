package tests

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"crossshare-server/internal/audit"
	"crossshare-server/internal/config"
	"crossshare-server/internal/crypto"
	"crossshare-server/internal/db"
	"crossshare-server/internal/handler"
	"crossshare-server/internal/middleware"
	"crossshare-server/internal/migration"
	"crossshare-server/internal/safekeep"
	"crossshare-server/internal/scheduler"
	"crossshare-server/internal/server"
	"crossshare-server/internal/service"
	"crossshare-server/internal/settings"
	"crossshare-server/internal/storage"
)

type testHarness struct {
	router      *gin.Engine
	store       *db.Store
	cipher      *crypto.Cipher
	settingsMgr *settings.Manager
	auditRec    *audit.Recorder
	sched       *scheduler.Engine
	mig         *migration.Service
	adminH      *handler.AdminHandler
}

func setupFullApp(t *testing.T, skServer *httptest.Server) *testHarness {
	t.Helper()
	dir := t.TempDir()
	cfg := defaultConfig()
	cfg.Server.DataDir = dir

	key, err := crypto.LoadOrGenerateMasterKey(dir, "")
	require.NoError(t, err)
	cipher, err := crypto.NewCipher(key)
	require.NoError(t, err)

	dbStore, err := db.Open(filepath.Join(dir, "crossshare.db"), dir)
	require.NoError(t, err)
	t.Cleanup(func() { _ = dbStore.Close() })

	settingsMgr, err := settings.NewManager(dbStore, cipher)
	require.NoError(t, err)

	logger := zerolog.Nop()
	auditRec := audit.NewRecorder(dbStore, settingsMgr, logger)
	auditRec.Start()
	t.Cleanup(auditRec.Stop)

	memStore := storage.NewInMemoryStorage(logger)
	shareSvc := service.NewShareService(memStore, settingsMgr, logger)
	p2pSvc := service.NewP2PService(logger)
	migSvc := migration.NewService(dbStore, cipher)

	skClient := safekeep.NewClient()
	if skServer != nil {
		skClient = safekeep.NewClientWithHTTP(skServer.Client())
	}
	sched := scheduler.NewEngine(dbStore, memStore, p2pSvc, settingsMgr, auditRec, cipher, migSvc, skClient, logger)

	adminH := handler.NewAdminHandler(dbStore, cipher, settingsMgr, auditRec, sched, migSvc, memStore, p2pSvc, service.NewAdminService(dbStore, cipher), logger)
	rl := middleware.NewRateLimiter(settingsMgr)

	r := server.NewRouter(server.Params{
		Version:       "test",
		Config:        cfg,
		Logger:        logger,
		Store:         dbStore,
		Settings:      settingsMgr,
		HealthHandler: handler.NewHealthHandler(),
		PushHandler:   handler.NewPushHandler(shareSvc, settingsMgr, auditRec, logger),
		PullHandler:   handler.NewPullHandler(shareSvc, auditRec, logger),
		P2PHandler:    handler.NewP2PHandler(p2pSvc, auditRec, logger),
		AdminHandler:  adminH,
		RateLimiter:   rl,
	})

	return &testHarness{
		router:      r,
		store:       dbStore,
		cipher:      cipher,
		settingsMgr: settingsMgr,
		auditRec:    auditRec,
		sched:       sched,
		mig:         migSvc,
		adminH:      adminH,
	}
}

func doAdminReq(r *gin.Engine, method, path string, body io.Reader, cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, body)
	for _, ck := range cookies {
		req.AddCookie(ck)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestClientWorksBeforeAdminInitialized(t *testing.T) {
	h := setupFullApp(t, nil)

	// Confirm admin is NOT initialized
	w := doAdminReq(h.router, "GET", "/admin/api/v1/setup/status", nil, nil, nil)
	require.Equal(t, http.StatusOK, w.Code)
	var st struct {
		Initialized bool `json:"initialized"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &st))
	assert.False(t, st.Initialized)

	// Public client config exposes server default transfer mode even before admin setup
	wCfg := doRequest(h.router, "GET", "/api/v1/config", nil, nil)
	require.Equal(t, http.StatusOK, wCfg.Code)
	cfgResp := parseResponse(t, wCfg)
	var cfgData struct {
		DefaultTransferMode string `json:"default_transfer_mode"`
	}
	require.NoError(t, json.Unmarshal(cfgResp.Data, &cfgData))
	assert.Equal(t, db.TransferModeServer, cfgData.DefaultTransferMode)

	// Client push & pull must still succeed without admin initialized
	key := pushTextHelper(t, h.router, "works without admin setup")
	wPull := doRequest(h.router, "GET", "/api/v1/pull/"+key, nil, map[string]string{"Accept": "application/json"})
	require.Equal(t, http.StatusOK, wPull.Code)
	resp := parseResponse(t, wPull)
	var pullData modelPullText
	require.NoError(t, json.Unmarshal(resp.Data, &pullData))
	assert.Equal(t, "works without admin setup", pullData.Text)
}

type modelPullText struct {
	Text string `json:"text"`
}

func TestAdminEndToEndFlow(t *testing.T) {
	var uploadedBundle []byte
	skSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "sk_e2e_key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/api/v1/upstreams" {
			_, _ = w.Write([]byte(`{"items":[{"name":"s3-primary"}]}`))
			return
		}
		if r.URL.Path == "/api/v1/backups" {
			require.NoError(t, r.ParseMultipartForm(10<<20))
			f, _, err := r.FormFile("file")
			require.NoError(t, err)
			defer f.Close()
			uploadedBundle, _ = io.ReadAll(f)
			_, _ = w.Write([]byte(`{"task":{"id":"tsk-1","status":"succeeded"}}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer skSrv.Close()

	h := setupFullApp(t, skSrv)

	// 1. Setup initial admin
	initBody, _ := json.Marshal(map[string]string{"username": "admin", "password": "password123"})
	w := doAdminReq(h.router, "POST", "/admin/api/v1/setup/init", bytes.NewReader(initBody), nil, map[string]string{"Content-Type": "application/json"})
	require.Equal(t, http.StatusCreated, w.Code)
	cookies := w.Result().Cookies()
	require.NotEmpty(t, cookies)

	// Second init attempt rejected
	w2 := doAdminReq(h.router, "POST", "/admin/api/v1/setup/init", bytes.NewReader(initBody), nil, map[string]string{"Content-Type": "application/json"})
	assert.Equal(t, http.StatusConflict, w2.Code)

	// 2. Settings hot reload: enable client JWT auth
	genW := doAdminReq(h.router, "POST", "/admin/api/v1/settings/generate-jwt-secret", nil, cookies, nil)
	require.Equal(t, http.StatusOK, genW.Code)
	var genRes struct {
		Secret string `json:"client_jwt_secret"`
	}
	require.NoError(t, json.Unmarshal(genW.Body.Bytes(), &genRes))
	require.NotEmpty(t, genRes.Secret)

	updSettings, _ := json.Marshal(map[string]any{
		"default_ttl":           900,
		"max_ttl":               86400,
		"text_json_limit":       1048576,
		"files_push_limit":      20971520,
		"max_files_per_push":    20,
		"ratelimit_enable":      true,
		"ratelimit_rpm":         100,
		"client_auth_enable":    true,
		"client_jwt_secret":     genRes.Secret,
		"audit_client_ops":      true,
		"audit_retention_days":  90,
		"default_transfer_mode": "smart",
	})
	wSet := doAdminReq(h.router, "PUT", "/admin/api/v1/settings", bytes.NewReader(updSettings), cookies, map[string]string{"Content-Type": "application/json"})
	require.Equal(t, http.StatusOK, wSet.Code)

	// Invalid default_transfer_mode rejected
	badSettings, _ := json.Marshal(map[string]any{
		"default_ttl":           900,
		"max_ttl":               86400,
		"text_json_limit":       1048576,
		"files_push_limit":      20971520,
		"max_files_per_push":    20,
		"ratelimit_enable":      true,
		"ratelimit_rpm":         100,
		"client_auth_enable":    true,
		"audit_client_ops":      true,
		"audit_retention_days":  90,
		"default_transfer_mode": "invalid",
	})
	wBadSet := doAdminReq(h.router, "PUT", "/admin/api/v1/settings", bytes.NewReader(badSettings), cookies, map[string]string{"Content-Type": "application/json"})
	assert.Equal(t, http.StatusBadRequest, wBadSet.Code)

	// Public /api/v1/config remains readable without client JWT and hot-reloads default_transfer_mode
	wCfg := doRequest(h.router, "GET", "/api/v1/config", nil, nil)
	require.Equal(t, http.StatusOK, wCfg.Code)
	cfgResp := parseResponse(t, wCfg)
	var cfgData struct {
		DefaultTransferMode string `json:"default_transfer_mode"`
	}
	require.NoError(t, json.Unmarshal(cfgResp.Data, &cfgData))
	assert.Equal(t, db.TransferModeSmart, cfgData.DefaultTransferMode)

	// Client push without token now rejected!
	txtBody, _ := json.Marshal(map[string]any{"text": "denied"})
	wNoAuth := doRequest(h.router, "POST", "/api/v1/push/text", bytes.NewReader(txtBody), map[string]string{"Content-Type": "application/json"})
	assert.Equal(t, http.StatusUnauthorized, wNoAuth.Code)

	// Client push with newly configured secret succeeds with new default TTL=900!
	tok := createJWTToken(genRes.Secret, "cli-user")
	txtBody2, _ := json.Marshal(map[string]any{"text": "allowed"})
	wAuth := doRequest(h.router, "POST", "/api/v1/push/text", bytes.NewReader(txtBody2), map[string]string{
		"Content-Type":  "application/json",
		"Authorization": "Bearer " + tok,
	})
	require.Equal(t, http.StatusOK, wAuth.Code)
	respAuth := parseResponse(t, wAuth)
	var pushOut struct {
		Key string `json:"key"`
		TTL int    `json:"ttl"`
	}
	require.NoError(t, json.Unmarshal(respAuth.Data, &pushOut))
	assert.Equal(t, 900, pushOut.TTL)

	// 3. Audit logs recorded client push and admin actions
	time.Sleep(50 * time.Millisecond)
	wAudit := doAdminReq(h.router, "GET", "/admin/api/v1/audit-logs?actor_type=client&share_key="+pushOut.Key, nil, cookies, nil)
	require.Equal(t, http.StatusOK, wAudit.Code)
	var auditRes struct {
		Items []db.AuditLog `json:"items"`
		Total int64         `json:"total"`
	}
	require.NoError(t, json.Unmarshal(wAudit.Body.Bytes(), &auditRes))
	assert.Equal(t, int64(1), auditRes.Total)
	assert.Equal(t, "push.text", auditRes.Items[0].Action)

	wCSV := doAdminReq(h.router, "GET", "/admin/api/v1/audit-logs/export?format=csv", nil, cookies, nil)
	require.Equal(t, http.StatusOK, wCSV.Code)
	assert.Contains(t, wCSV.Body.String(), "settings.update")

	// 4. Cron jobs & SafeKeep backup
	wJobs := doAdminReq(h.router, "GET", "/admin/api/v1/cron-jobs", nil, cookies, nil)
	require.Equal(t, http.StatusOK, wJobs.Code)
	var jobsRes struct {
		Items []db.CronJob `json:"items"`
	}
	require.NoError(t, json.Unmarshal(wJobs.Body.Bytes(), &jobsRes))
	var skJobID string
	for _, j := range jobsRes.Items {
		if j.JobKey == "safekeep_backup" {
			skJobID = j.ID
			assert.False(t, j.Enabled)
		}
	}
	require.NotEmpty(t, skJobID)

	updCron, _ := json.Marshal(map[string]any{
		"cron_expr":   "0 3 * * 0",
		"enabled":     true,
		"timeout_sec": 300,
		"config": map[string]any{
			"api_base_url":   skSrv.URL,
			"api_key":        "sk_e2e_key",
			"path":           "cshare-backups",
			"mode":           "sync",
			"include_admins": true,
		},
	})
	wUpdCron := doAdminReq(h.router, "PUT", "/admin/api/v1/cron-jobs/"+skJobID, bytes.NewReader(updCron), cookies, map[string]string{"Content-Type": "application/json"})
	require.Equal(t, http.StatusOK, wUpdCron.Code)

	wTestSK := doAdminReq(h.router, "POST", "/admin/api/v1/cron-jobs/"+skJobID+"/test-safekeep", bytes.NewReader([]byte(`{}`)), cookies, map[string]string{"Content-Type": "application/json"})
	require.Equal(t, http.StatusOK, wTestSK.Code)

	wRunSK := doAdminReq(h.router, "POST", "/admin/api/v1/cron-jobs/"+skJobID+"/run", nil, cookies, nil)
	require.Equal(t, http.StatusOK, wRunSK.Code)
	assert.NotEmpty(t, uploadedBundle)

	// 5. Migration export (plain) + inspect + import on second instance
	expBody, _ := json.Marshal(map[string]any{"include_admins": true, "passphrase": ""})
	wExp := doAdminReq(h.router, "POST", "/admin/api/v1/migration/export", bytes.NewReader(expBody), cookies, map[string]string{"Content-Type": "application/json"})
	require.Equal(t, http.StatusOK, wExp.Code)
	bundleBytes := wExp.Body.Bytes()

	h2 := setupFullApp(t, nil)
	// First create an admin on h2 so we can call inspect/import
	wInit2 := doAdminReq(h2.router, "POST", "/admin/api/v1/setup/init", bytes.NewReader(initBody), nil, map[string]string{"Content-Type": "application/json"})
	require.Equal(t, http.StatusCreated, wInit2.Code)
	cookies2 := wInit2.Result().Cookies()

	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	fw, err := mw.CreateFormFile("file", "test.csbundle")
	require.NoError(t, err)
	_, _ = fw.Write(bundleBytes)
	_ = mw.WriteField("mode", "merge")
	_ = mw.WriteField("conflict_strategy", "overwrite")
	_ = mw.WriteField("include_admins", "true")
	_ = mw.Close()

	wImp := doAdminReq(h2.router, "POST", "/admin/api/v1/migration/import", bytes.NewReader(mpBuf.Bytes()), cookies2, map[string]string{"Content-Type": mw.FormDataContentType()})
	require.Equal(t, http.StatusOK, wImp.Code)
	assert.Equal(t, 900, h2.settingsMgr.Get().DefaultTTL)
	assert.True(t, h2.settingsMgr.Get().ClientAuthEnable)
	assert.Equal(t, genRes.Secret, h2.settingsMgr.Get().ClientJWTSecret)
	assert.Equal(t, db.TransferModeSmart, h2.settingsMgr.Get().DefaultTransferMode)

	// 6. Dashboard summary
	wDash := doAdminReq(h.router, "GET", "/admin/api/v1/dashboard/summary", nil, cookies, nil)
	require.Equal(t, http.StatusOK, wDash.Code)
}

func TestAdminResetPasswordFlow(t *testing.T) {
	h := setupFullApp(t, nil)

	// 1. BootstrapReset when disabled does nothing
	var noopBuf bytes.Buffer
	tempPass, err := h.adminH.BootstrapReset(t.Context(), &noopBuf)
	require.NoError(t, err)
	assert.Empty(t, tempPass)
	assert.Empty(t, noopBuf.String())

	// 2. Initialize first admin (custom username, not necessarily "admin")
	initBody, _ := json.Marshal(map[string]string{"username": "eagle", "password": "oldpassword123"})
	wInit := doAdminReq(h.router, "POST", "/admin/api/v1/setup/init", bytes.NewReader(initBody), nil, map[string]string{"Content-Type": "application/json"})
	require.Equal(t, http.StatusCreated, wInit.Code)
	oldCookies := wInit.Result().Cookies()
	require.NotEmpty(t, oldCookies)

	wDash := doAdminReq(h.router, "GET", "/admin/api/v1/dashboard/summary", nil, oldCookies, nil)
	require.Equal(t, http.StatusOK, wDash.Code)

	// 3. Simulate restart with RESET_ADMIN=true
	h.adminH.SetResetAdmin(true)
	var outBuf bytes.Buffer
	tempPass, err = h.adminH.BootstrapReset(t.Context(), &outBuf)
	require.NoError(t, err)
	assert.NotEmpty(t, tempPass)
	assert.Contains(t, outBuf.String(), "eagle")
	assert.Contains(t, outBuf.String(), tempPass)

	// Setup status exposes reset_admin_env_active=true
	wSt := doAdminReq(h.router, "GET", "/admin/api/v1/setup/status", nil, nil, nil)
	require.Equal(t, http.StatusOK, wSt.Code)
	var st struct {
		Initialized         bool `json:"initialized"`
		ResetAdminEnvActive bool `json:"reset_admin_env_active"`
	}
	require.NoError(t, json.Unmarshal(wSt.Body.Bytes(), &st))
	assert.True(t, st.Initialized)
	assert.True(t, st.ResetAdminEnvActive)

	// Old session and old password are invalidated
	wOldSess := doAdminReq(h.router, "GET", "/admin/api/v1/dashboard/summary", nil, oldCookies, nil)
	assert.Equal(t, http.StatusUnauthorized, wOldSess.Code)

	badLogin, _ := json.Marshal(map[string]string{"username": "eagle", "password": "oldpassword123"})
	wBadLogin := doAdminReq(h.router, "POST", "/admin/api/v1/auth/login", bytes.NewReader(badLogin), nil, map[string]string{"Content-Type": "application/json"})
	assert.Equal(t, http.StatusUnauthorized, wBadLogin.Code)

	// 4. Login with temporary password succeeds with must_change_password=true
	tmpLogin, _ := json.Marshal(map[string]string{"username": "eagle", "password": tempPass})
	wTmpLogin := doAdminReq(h.router, "POST", "/admin/api/v1/auth/login", bytes.NewReader(tmpLogin), nil, map[string]string{"Content-Type": "application/json"})
	require.Equal(t, http.StatusOK, wTmpLogin.Code)
	var loginRes struct {
		Admin               db.Admin `json:"admin"`
		ResetAdminEnvActive bool     `json:"reset_admin_env_active"`
	}
	require.NoError(t, json.Unmarshal(wTmpLogin.Body.Bytes(), &loginRes))
	assert.True(t, loginRes.Admin.MustChangePassword)
	assert.True(t, loginRes.ResetAdminEnvActive)
	tempCookies := wTmpLogin.Result().Cookies()
	require.NotEmpty(t, tempCookies)

	// Console endpoints are blocked until password is changed, while /auth/me remains accessible
	wMe := doAdminReq(h.router, "GET", "/admin/api/v1/auth/me", nil, tempCookies, nil)
	require.Equal(t, http.StatusOK, wMe.Code)

	wBlocked := doAdminReq(h.router, "GET", "/admin/api/v1/dashboard/summary", nil, tempCookies, nil)
	require.Equal(t, http.StatusForbidden, wBlocked.Code)
	assert.Contains(t, wBlocked.Body.String(), "password_change_required")

	// 5. Forced password change succeeds without old_password
	chgBody, _ := json.Marshal(map[string]string{"new_password": "newStrongPassword123"})
	wChg := doAdminReq(h.router, "PUT", "/admin/api/v1/auth/password", bytes.NewReader(chgBody), tempCookies, map[string]string{"Content-Type": "application/json"})
	require.Equal(t, http.StatusOK, wChg.Code)
	var chgRes struct {
		Status string   `json:"status"`
		Admin  db.Admin `json:"admin"`
	}
	require.NoError(t, json.Unmarshal(wChg.Body.Bytes(), &chgRes))
	assert.Equal(t, "ok", chgRes.Status)
	assert.False(t, chgRes.Admin.MustChangePassword)
	newCookies := wChg.Result().Cookies()
	require.NotEmpty(t, newCookies)

	// Old temporary session is invalidated and new session can access console
	wTmpAfter := doAdminReq(h.router, "GET", "/admin/api/v1/dashboard/summary", nil, tempCookies, nil)
	assert.Equal(t, http.StatusUnauthorized, wTmpAfter.Code)

	wAllowed := doAdminReq(h.router, "GET", "/admin/api/v1/dashboard/summary", nil, newCookies, nil)
	require.Equal(t, http.StatusOK, wAllowed.Code)
}

func TestAdminResetWhenEmptyAndConfigEnv(t *testing.T) {
	h := setupFullApp(t, nil)
	h.adminH.SetResetAdmin(true)

	var outBuf bytes.Buffer
	tempPass, err := h.adminH.BootstrapReset(t.Context(), &outBuf)
	require.NoError(t, err)
	assert.Empty(t, tempPass)
	assert.Contains(t, outBuf.String(), "No Admin Accounts Found")

	t.Setenv("RESET_ADMIN", "true")
	cfg, err := config.New()
	require.NoError(t, err)
	assert.True(t, cfg.Server.ResetAdmin)

	t.Setenv("RESET_ADMIN", "false")
	cfg2, err := config.New()
	require.NoError(t, err)
	assert.False(t, cfg2.Server.ResetAdmin)
}

func TestAdminCronTimezoneSettingsAndScheduler(t *testing.T) {
	h := setupFullApp(t, nil)
	require.NoError(t, h.sched.Start())
	defer h.sched.Stop()

	initBody, _ := json.Marshal(map[string]string{"username": "admin", "password": "password123"})
	wInit := doAdminReq(h.router, "POST", "/admin/api/v1/setup/init", bytes.NewReader(initBody), nil, map[string]string{"Content-Type": "application/json"})
	require.Equal(t, http.StatusCreated, wInit.Code)
	cookies := wInit.Result().Cookies()

	// Invalid timezone rejected
	badBody, _ := json.Marshal(map[string]any{
		"default_ttl":          600,
		"max_ttl":              86400,
		"text_json_limit":      1048576,
		"files_push_limit":     20971520,
		"max_files_per_push":   20,
		"ratelimit_enable":     true,
		"ratelimit_rpm":        20,
		"client_auth_enable":   false,
		"audit_client_ops":     true,
		"audit_retention_days": 90,
		"cron_timezone":        "Mars/Olympus",
	})
	wBad := doAdminReq(h.router, "PUT", "/admin/api/v1/settings", bytes.NewReader(badBody), cookies, map[string]string{"Content-Type": "application/json"})
	assert.Equal(t, http.StatusBadRequest, wBad.Code)

	// Valid timezone saved and applied immediately to scheduler & preview
	okBody, _ := json.Marshal(map[string]any{
		"default_ttl":          600,
		"max_ttl":              86400,
		"text_json_limit":      1048576,
		"files_push_limit":     20971520,
		"max_files_per_push":   20,
		"ratelimit_enable":     true,
		"ratelimit_rpm":        20,
		"client_auth_enable":   false,
		"audit_client_ops":     true,
		"audit_retention_days": 90,
		"cron_timezone":        "Asia/Shanghai",
	})
	wOK := doAdminReq(h.router, "PUT", "/admin/api/v1/settings", bytes.NewReader(okBody), cookies, map[string]string{"Content-Type": "application/json"})
	require.Equal(t, http.StatusOK, wOK.Code)

	var gotSettings db.SystemSettings
	require.NoError(t, json.Unmarshal(wOK.Body.Bytes(), &gotSettings))
	assert.Equal(t, "Asia/Shanghai", gotSettings.CronTimezone)

	// Preview endpoint uses configured timezone
	prevBody, _ := json.Marshal(map[string]string{"schedule": "0 3 * * *"})
	wPrev := doAdminReq(h.router, "POST", "/admin/api/v1/cron-jobs/preview", bytes.NewReader(prevBody), cookies, map[string]string{"Content-Type": "application/json"})
	require.Equal(t, http.StatusOK, wPrev.Code)
	var prevRes struct {
		NextRuns []time.Time `json:"next_runs"`
		Timezone string      `json:"timezone"`
	}
	require.NoError(t, json.Unmarshal(wPrev.Body.Bytes(), &prevRes))
	assert.Equal(t, "Asia/Shanghai", prevRes.Timezone)
	require.Len(t, prevRes.NextRuns, 5)
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)
	assert.Equal(t, 3, prevRes.NextRuns[0].In(shanghai).Hour())
	assert.Equal(t, 19, prevRes.NextRuns[0].UTC().Hour())

	// Cron jobs list returns timezone and updated next_run_at
	wJobs := doAdminReq(h.router, "GET", "/admin/api/v1/cron-jobs", nil, cookies, nil)
	require.Equal(t, http.StatusOK, wJobs.Code)
	var jobsRes struct {
		Items    []db.CronJob `json:"items"`
		Timezone string       `json:"timezone"`
	}
	require.NoError(t, json.Unmarshal(wJobs.Body.Bytes(), &jobsRes))
	assert.Equal(t, "Asia/Shanghai", jobsRes.Timezone)
	var foundAuditCleanup bool
	for _, j := range jobsRes.Items {
		if j.JobKey == "cleanup_audit_logs" {
			foundAuditCleanup = true
			require.NotNil(t, j.NextRunAt)
			assert.Equal(t, 2, j.NextRunAt.In(shanghai).Hour())
			assert.Equal(t, 18, j.NextRunAt.UTC().Hour())
		}
	}
	assert.True(t, foundAuditCleanup)
}
