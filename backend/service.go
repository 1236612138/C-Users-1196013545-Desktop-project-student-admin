package backend

// LoginResp：把多返回值封装成一个对象，便于 Wails 绑定到前端
type LoginResp struct {
	Token string  `json:"token"`
	Sess  Session `json:"sess"`
}

// Service 层：只负责鉴权和转发调用，所有实际逻辑都在 Store 层实现。
type Service struct {
	store *Store
}

// NewService 用于从 main.go 传入已初始化的 Store
func NewService(store *Store) *Service {
	return &Service{store: store}
}

// ===== Demo 学生表 CRUD（无鉴权版本，兼容旧前端）=====

func (s *Service) List() ([]Student, error) { return s.store.List() }
func (s *Service) Create(name, dept string, score int) error {
	return s.store.Create(name, dept, score)
}
func (s *Service) Delete(id int64) error { return s.store.Delete(id) }

// ===== 读取大学库视图（无鉴权版本，兼容旧前端）=====

func (s *Service) Transcript(studentID int64, limit, offset int) ([]TranscriptRow, error) {
	return s.store.QueryTranscript(studentID, limit, offset)
}
func (s *Service) GPA(studentID int64, limit, offset int) ([]GPAEntry, error) {
	return s.store.QueryGPA(studentID, limit, offset)
}
func (s *Service) Schedule(studentID int64, term string, limit, offset int) ([]ScheduleRow, error) {
	return s.store.QuerySchedule(studentID, term, limit, offset)
}
func (s *Service) Tuition(studentID int64) ([]TuitionRow, error) {
	return s.store.QueryTuition(studentID)
}

// ===== 选课/退课（无鉴权版本，兼容旧前端）=====

func (s *Service) Enroll(studentID, sectionID int64) (string, error) {
	return s.store.Enroll(studentID, sectionID)
}
func (s *Service) Drop(studentID, sectionID int64) (string, error) {
	return s.store.Drop(studentID, sectionID)
}

// ===== 登录 / 登出 =====

func (s *Service) Login(userID int64, password string) (LoginResp, error) {
	token, sess, err := s.store.Login(userID, password)
	if err != nil {
		return LoginResp{}, err
	}
	return LoginResp{Token: token, Sess: sess}, nil
}
func (s *Service) Logout(token string) { s.store.Logout(token) }
func (s *Service) WhoAmI(token string) (Session, error) {
	sess, err := s.store.getSession(token)
	if err != nil {
		return Session{}, err
	}
	return *sess, nil
}

// ===== 修改密码（带鉴权）=====

func (s *Service) ChangePasswordAuth(token, oldPwd, newPwd string) error {
	return s.store.ChangePassword(token, oldPwd, newPwd)
}

// ===== 鉴权封装的查询接口 =====

func (s *Service) TranscriptAuth(token string, studentID int64, limit, offset int) ([]TranscriptRow, error) {
	sess, err := s.store.mustRole(token, "student", "teacher", "admin")
	if err != nil {
		return nil, err
	}
	if sess.Role == "student" {
		studentID = sess.UserID
	}
	return s.store.QueryTranscript(studentID, limit, offset)
}
func (s *Service) GPAAuth(token string, studentID int64, limit, offset int) ([]GPAEntry, error) {
	sess, err := s.store.mustRole(token, "student", "teacher", "admin")
	if err != nil {
		return nil, err
	}
	if sess.Role == "student" {
		studentID = sess.UserID
	}
	return s.store.QueryGPA(studentID, limit, offset)
}
func (s *Service) ScheduleAuth(token string, studentID int64, term string, limit, offset int) ([]ScheduleRow, error) {
	sess, err := s.store.mustRole(token, "student", "teacher", "admin")
	if err != nil {
		return nil, err
	}
	if sess.Role == "student" {
		studentID = sess.UserID
	}
	return s.store.QuerySchedule(studentID, term, limit, offset)
}
func (s *Service) TuitionAuth(token string, studentID int64) ([]TuitionRow, error) {
	sess, err := s.store.mustRole(token, "student", "admin")
	if err != nil {
		return nil, err
	}
	if sess.Role == "student" {
		studentID = sess.UserID
	}
	return s.store.QueryTuition(studentID)
}

// ===== 选课 / 退课（带鉴权）=====

func (s *Service) EnrollAuth(token string, sectionID int64) (string, error) {
	sess, err := s.store.mustRole(token, "student", "admin")
	if err != nil {
		return "", err
	}
	return s.store.Enroll(sess.UserID, sectionID)
}
func (s *Service) DropAuth(token string, sectionID int64) (string, error) {
	sess, err := s.store.mustRole(token, "student", "admin")
	if err != nil {
		return "", err
	}
	return s.store.Drop(sess.UserID, sectionID)
}

// ===== 学生表 CRUD（仅管理员，带鉴权）=====

func (s *Service) ListAuth(token string) ([]Student, error) {
	if _, err := s.store.mustRole(token, "admin"); err != nil {
		return nil, err
	}
	return s.store.List()
}
func (s *Service) CreateAuth(token string, name, dept string, score int) error {
	if _, err := s.store.mustRole(token, "admin"); err != nil {
		return err
	}
	return s.store.Create(name, dept, score)
}
func (s *Service) DeleteAuth(token string, id int64) error {
	if _, err := s.store.mustRole(token, "admin"); err != nil {
		return err
	}
	return s.store.Delete(id)
}

// =====（新增）级联删除学生账号（仅管理员）=====
// 删除 demo students 表中的学生 + users 表中对应 student 账号
func (s *Service) DeleteStudentAuth(token string, studentID int64) error {
	return s.store.DeleteStudent(token, studentID)
}

// ===== 支付接口（带鉴权）=====

func (s *Service) PayAuth(token string, billID int64, amount float64) (PayResult, error) {
	if _, err := s.store.mustRole(token, "student", "admin"); err != nil {
		return PayResult{}, err
	}
	return s.store.Pay(token, billID, amount)
}
