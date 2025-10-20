package backend

import (
	"encoding/json"
	"log"
	"net/http"
	"time"
)

type apiServer struct {
	svc *Service
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	// 简单 CORS，方便本机/工具测试
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (a *apiServer) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		UserID   int64  `json:"user_id"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSON(w, 400, map[string]any{"error": "bad json: " + err.Error()})
		return
	}
	resp, err := a.svc.Login(in.UserID, in.Password)
	if err != nil {
		writeJSON(w, 401, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, 200, resp)
}

func (a *apiServer) enroll(w http.ResponseWriter, r *http.Request) {
	token := r.Header.Get("X-Token")
	if token == "" {
		writeJSON(w, 401, map[string]any{"error": "missing X-Token"})
		return
	}
	var in struct {
		SectionID int64 `json:"section_id"`
		StudentID int64 `json:"student_id,omitempty"` // 管理员可指定
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSON(w, 400, map[string]any{"error": "bad json: " + err.Error()})
		return
	}

	// 带鉴权：学生用自己 ID，管理员可传 student_id
	if in.StudentID > 0 {
		// 管理员调用的老接口（无 token 版）——为了压测简单：
		// 也可以改成 EnrollAuth 并解析 body.student_id，这里保持简单直通。
	}
	// 用带鉴权的新接口（学生/管理员）
	msg, err := a.svc.EnrollAuth(token, in.SectionID)
	if err != nil {
		writeJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	// 为了 k6 简单解析，直接返回纯文本字符串
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(msg))
}

func (a *apiServer) pay(w http.ResponseWriter, r *http.Request) {
	token := r.Header.Get("X-Token")
	if token == "" {
		writeJSON(w, 401, map[string]any{"error": "missing X-Token"})
		return
	}
	var in struct {
		BillID int64   `json:"bill_id"`
		Amount float64 `json:"amount"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSON(w, 400, map[string]any{"error": "bad json: " + err.Error()})
		return
	}
	res, err := a.svc.PayAuth(token, in.BillID, in.Amount)
	if err != nil {
		writeJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, 200, res)
}

// 可选：健康检查/时间
func (a *apiServer) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, 200, map[string]any{"ok": true, "ts": time.Now().Format(time.RFC3339)})
}

func StartHTTPAPI(svc *Service, addr string) {
	mux := http.NewServeMux()
	api := &apiServer{svc: svc}
	mux.HandleFunc("/api/login", api.login)
	mux.HandleFunc("/api/enroll", api.enroll)
	mux.HandleFunc("/api/pay", api.pay)
	mux.HandleFunc("/healthz", api.health)

	srv := &http.Server{
		Addr:              addr, // 例如 ":8080"
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		log.Println(">> HTTP API listening on", addr)
		if err := srv.ListenAndServe(); err != nil && err.Error() != "http: Server closed" {
			log.Println("api server error:", err)
		}
	}()
}
