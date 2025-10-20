package backend

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"

	"github.com/IBM/sarama"
	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/redis/go-redis/v9"
)

// ===== Demo 学生表（兼容原来的前端 Demo） =====

type Student struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Dept  string `json:"dept"`
	Score int    `json:"score"`
}

type Store struct {
	db *sql.DB

	// 强制依赖
	rdb     *redis.Client
	kfkProd sarama.SyncProducer
	amqCh   *amqp.Channel
	amqConn *amqp.Connection

	// 运行参数
	redisEnrollLockTTL time.Duration
}

// NewStore：连接 MySQL + Redis + Kafka + RabbitMQ
func NewStore(dsn string) (*Store, error) {
	// MySQL
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		// 自动建库再连（兼容你之前的逻辑）
		if strings.Contains(err.Error(), "1049") || strings.Contains(strings.ToLower(err.Error()), "unknown database") {
			i := strings.Index(dsn, ")/")
			if i <= 0 {
				return nil, fmt.Errorf("mysql ping: %w", err)
			}
			hostPart := dsn[:i+1]
			right := dsn[i+2:]
			dbname := right
			if j := strings.Index(right, "?"); j >= 0 {
				dbname = right[:j]
			}
			noDBDSN := hostPart + "/"
			if j := strings.Index(right, "?"); j >= 0 {
				noDBDSN += right[j:]
			}
			admin, e2 := sql.Open("mysql", noDBDSN)
			if e2 != nil {
				return nil, e2
			}
			defer admin.Close()
			if _, e2 = admin.Exec("CREATE DATABASE IF NOT EXISTS `" + dbname + "` DEFAULT CHARACTER SET utf8mb4"); e2 != nil {
				return nil, fmt.Errorf("create database %s: %w", dbname, e2)
			}
			_ = db.Close()
			db, err = sql.Open("mysql", dsn)
			if err != nil {
				return nil, err
			}
			if err := db.Ping(); err != nil {
				return nil, fmt.Errorf("mysql ping after create: %w", err)
			}
		} else {
			return nil, fmt.Errorf("mysql ping: %w", err)
		}
	}

	var dbname, host string
	_ = db.QueryRow("SELECT DATABASE()").Scan(&dbname)
	_ = db.QueryRow("SELECT @@hostname").Scan(&host)
	fmt.Println(">> DSN USING:", dsn)
	fmt.Println(">> CONNECTED DB:", dbname, " @host:", host)

	// 连接池
	db.SetMaxOpenConns(500)
	db.SetMaxIdleConns(250)
	db.SetConnMaxIdleTime(5 * time.Minute)

	// demo 表（与大学库无关，仅供演示）
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS students(
        id BIGINT PRIMARY KEY AUTO_INCREMENT,
        name VARCHAR(64) NOT NULL,
        dept VARCHAR(32) NOT NULL,
        score INT DEFAULT 0,
        created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
    ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;`); err != nil {
		return nil, err
	}
	var cnt int
	_ = db.QueryRow("SELECT COUNT(*) FROM students").Scan(&cnt)
	fmt.Printf("✅ 数据库连接成功，students 表共有 %d 条记录\n", cnt)

	// 只保留“建表 / 插入示例账号（不写密码列，走数据库默认值）”；完全取消自愈/重写密码
	if err := ensureAuthSchemaNoHeal(db); err != nil {
		return nil, fmt.Errorf("ensure auth schema: %w", err)
	}

	st := &Store{
		db:                 db,
		redisEnrollLockTTL: 5 * time.Second,
	}
	// Redis / Kafka / Rabbit
	if err := st.initRedis(); err != nil {
		return nil, err
	}
	if err := st.initKafka(); err != nil {
		return nil, err
	}
	if err := st.initRabbit(); err != nil {
		return nil, err
	}
	return st, nil
}

func getenvOr(k, def string) string {
	v := os.Getenv(k)
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

// ---------- 鉴权表（不自愈版本：不碰任何已有密码） ----------

func ensureAuthSchemaNoHeal(db *sql.DB) error {
	// 1) users 表（如果不存在就创建）
	// 注意：这里不设置任何 Go 侧默认值，密码默认值由 DB 自己的 DEFAULT 负责
	if _, err := db.Exec(`
CREATE TABLE IF NOT EXISTS users (
  user_id BIGINT PRIMARY KEY,
  role ENUM('student','teacher','admin') NOT NULL,
  display_name VARCHAR(64) NOT NULL,
  password_hash VARCHAR(100) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;`); err != nil {
		return err
	}

	// 2) 三个示例账号（仅当不存在时插入）；不写 password_hash，让其使用 DB 默认（你已设置为 123456 的 bcrypt）
	if _, err := db.Exec(`
INSERT IGNORE INTO users (user_id, role, display_name)
VALUES
(20001, 'student', '学生A'),
(30001, 'teacher', '老师A'),
(90001, 'admin',   '管理员');`); err != nil {
		return err
	}

	fmt.Println(">> AUTH SCHEMA READY (no password healing)")
	return nil
}

func (s *Store) initRedis() error {
	addr := getenvOr("REDIS_ADDR", "127.0.0.1:6379")
	pass := os.Getenv("REDIS_PASSWORD")

	r := redis.NewClient(&redis.Options{
		Addr:         addr,
		Password:     pass,
		DB:           0,
		ReadTimeout:  2 * time.Second,
		WriteTimeout: 2 * time.Second,
	})
	if err := r.Ping(context.Background()).Err(); err != nil {
		return fmt.Errorf("redis connect %s: %w", addr, err)
	}
	s.rdb = r
	fmt.Println(">> REDIS CONNECTED:", addr)
	return nil
}

func (s *Store) initKafka() error {
	brokers := getenvOr("KAFKA_BROKERS", "127.0.0.1:9092")
	list := strings.Split(brokers, ",")
	cfg := sarama.NewConfig()
	cfg.Producer.Return.Successes = true
	p, err := sarama.NewSyncProducer(list, cfg)
	if err != nil {
		return fmt.Errorf("kafka connect %s: %w", brokers, err)
	}
	s.kfkProd = p
	fmt.Println(">> KAFKA CONNECTED:", brokers)

	// 确保主题存在
	if admin, e2 := sarama.NewClusterAdmin(list, sarama.NewConfig()); e2 == nil {
		defer admin.Close()
		_ = admin.CreateTopic("enrollments", &sarama.TopicDetail{NumPartitions: 1, ReplicationFactor: 1}, false)
		_ = admin.CreateTopic("tuition.payments", &sarama.TopicDetail{NumPartitions: 1, ReplicationFactor: 1}, false)
	}
	return nil
}

func (s *Store) initRabbit() error {
	url := getenvOr("AMQP_URL", "amqp://app:apppass@127.0.0.1:5672/")
	conn, err := amqp.Dial(url)
	if err != nil {
		return fmt.Errorf("rabbitmq dial %s: %w", url, err)
	}
	ch, err := conn.Channel()
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("rabbitmq channel: %w", err)
	}
	if _, err := ch.QueueDeclare("enroll.events", true, false, false, false, nil); err != nil {
		_ = ch.Close()
		_ = conn.Close()
		return fmt.Errorf("rabbitmq declare queue: %w", err)
	}
	s.amqConn, s.amqCh = conn, ch
	fmt.Println(">> RABBITMQ CONNECTED")
	return nil
}

// ===== Demo 学生表 CRUD =====

func (s *Store) List() ([]Student, error) {
	rows, err := s.db.Query(`SELECT id,name,dept,score FROM students ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Student
	for rows.Next() {
		var st Student
		if err := rows.Scan(&st.ID, &st.Name, &st.Dept, &st.Score); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

func (s *Store) Create(name, dept string, score int) error {
	_, err := s.db.Exec(`INSERT INTO students(name,dept,score) VALUES (?,?,?)`, name, dept, score)
	return err
}

func (s *Store) Delete(id int64) error {
	_, err := s.db.Exec(`DELETE FROM students WHERE id=?`, id)
	return err
}

// DeleteStudent：仅管理员可执行，删除 demo students 与 users 表相应账号（role=student）
func (s *Store) DeleteStudent(token string, studentID int64) error {
	sess, err := s.mustRole(token, "admin") // 只有管理员能删
	if err != nil {
		return err
	}
	if studentID <= 0 {
		return fmt.Errorf("无效的 studentID")
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	// 先删 users（避免可能的外键/逻辑依赖）
	if _, err := tx.Exec(`DELETE FROM users WHERE user_id = ? AND role='student'`, studentID); err != nil {
		return fmt.Errorf("删除 users 失败: %w", err)
	}
	// 再删 demo 学生表
	if _, err := tx.Exec(`DELETE FROM students WHERE id = ?`, studentID); err != nil {
		return fmt.Errorf("删除 students 失败: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	fmt.Printf("🗑️ 管理员 %s 删除了学生 %d\n", sess.Name, studentID)
	return nil
}

// ===== 大学库 视图/表（时间统一 string） =====

type TranscriptRow struct {
	StudentID     int64    `json:"student_id"`
	StudentName   string   `json:"student_name"`
	DeptCode      string   `json:"dept_code"`
	CourseID      string   `json:"course_id"`
	CourseName    string   `json:"course_name"`
	Credit        float64  `json:"credit"`
	Score         float64  `json:"score"`
	GradePoint    *float64 `json:"grade_point,omitempty"`
	QualityPoints *float64 `json:"quality_points,omitempty"`
	GradedAt      string   `json:"graded_at,omitempty"`
}
type GPAEntry struct {
	StudentID    int64    `json:"student_id"`
	StudentName  string   `json:"student_name"`
	GPA          *float64 `json:"gpa,omitempty"`
	TotalCredits *float64 `json:"total_credits,omitempty"`
}
type ScheduleRow struct {
	StudentID   int64  `json:"student_id"`
	StudentName string `json:"student_name"`
	SectionID   int64  `json:"section_id"`
	CourseID    string `json:"course_id"`
	CourseName  string `json:"course_name"`
	TermCode    string `json:"term_code"`
	Weekday     int    `json:"weekday"`
	StartTime   string `json:"start_time"`
	EndTime     string `json:"end_time"`
	Room        string `json:"room"`
	Teacher     string `json:"teacher"`
	Status      string `json:"status"`
}
type TuitionRow struct {
	BillID      int64   `json:"bill_id"`
	StudentID   int64   `json:"student_id"`
	TermCode    string  `json:"term_code"`
	AmountDue   float64 `json:"amount_due"`
	Paid        float64 `json:"paid"`
	Scholarship float64 `json:"scholarship"`
	Balance     float64 `json:"balance"`
	GeneratedAt string  `json:"generated_at"`
}

// ===== 读取视图：SQL =====

func (s *Store) QueryTranscript(studentID int64, limit, offset int) ([]TranscriptRow, error) {
	args := []any{}
	sb := strings.Builder{}
	sb.WriteString(`
SELECT
  student_id, student_name, dept_code, course_id, course_name, credit, score,
  fn_score_to_point(score) AS grade_point,
  (fn_score_to_point(score) * credit) AS quality_points,
  DATE_FORMAT(graded_at, '%Y-%m-%d %H:%i:%s') AS graded_at
FROM v_student_transcript
`)
	if studentID > 0 {
		sb.WriteString("WHERE student_id=?\n")
		args = append(args, studentID)
	}
	sb.WriteString("ORDER BY student_id, course_id\n")
	if limit <= 0 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	sb.WriteString("LIMIT ? OFFSET ?")
	args = append(args, limit, offset)

	rows, err := s.db.Query(sb.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []TranscriptRow
	for rows.Next() {
		var r TranscriptRow
		if err := rows.Scan(
			&r.StudentID, &r.StudentName, &r.DeptCode, &r.CourseID, &r.CourseName,
			&r.Credit, &r.Score, &r.GradePoint, &r.QualityPoints, &r.GradedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) QueryGPA(studentID int64, limit, offset int) ([]GPAEntry, error) {
	args := []any{}
	sb := strings.Builder{}
	sb.WriteString(`
SELECT student_id, student_name, gpa, total_credits
FROM v_student_gpa
`)
	if studentID > 0 {
		sb.WriteString("WHERE student_id=?\n")
		args = append(args, studentID)
	}
	sb.WriteString("ORDER BY student_id\n")
	if limit <= 0 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	sb.WriteString("LIMIT ? OFFSET ?")
	args = append(args, limit, offset)

	rows, err := s.db.Query(sb.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []GPAEntry
	for rows.Next() {
		var r GPAEntry
		if err := rows.Scan(&r.StudentID, &r.StudentName, &r.GPA, &r.TotalCredits); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) QuerySchedule(studentID int64, term string, limit, offset int) ([]ScheduleRow, error) {
	if studentID <= 0 {
		return nil, errors.New("studentID required")
	}
	args := []any{studentID}
	sb := strings.Builder{}
	sb.WriteString(`
SELECT student_id, student_name, section_id, course_id, course_name, term_code,
       weekday,
       DATE_FORMAT(start_time, '%H:%i:%s') AS start_time,
       DATE_FORMAT(end_time,  '%H:%i:%s') AS end_time,
       room, teacher, status
FROM v_student_schedule
WHERE student_id=?
`)
	if term != "" {
		sb.WriteString("  AND term_code=?\n")
		args = append(args, term)
	}
	sb.WriteString("ORDER BY term_code, weekday, start_time\n")
	if limit <= 0 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	sb.WriteString("LIMIT ? OFFSET ?")
	args = append(args, limit, offset)

	rows, err := s.db.Query(sb.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ScheduleRow
	for rows.Next() {
		var r ScheduleRow
		if err := rows.Scan(
			&r.StudentID, &r.StudentName, &r.SectionID, &r.CourseID, &r.CourseName,
			&r.TermCode, &r.Weekday, &r.StartTime, &r.EndTime, &r.Room, &r.Teacher, &r.Status,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) QueryTuition(studentID int64) ([]TuitionRow, error) {
	if studentID <= 0 {
		return nil, errors.New("studentID required")
	}
	const q = `
SELECT b.bill_id, b.student_id, b.term_code, b.amount_due,
       IFNULL(p.paid,0) AS paid,
       IFNULL(sch.amount,0) AS scholarship,
       (b.amount_due - IFNULL(p.paid,0) - IFNULL(sch.amount,0)) AS balance,
       DATE_FORMAT(b.generated_at, '%Y-%m-%d %H:%i:%s') AS generated_at
FROM tuition_bills b
LEFT JOIN (
  SELECT bill_id, SUM(amount_paid) AS paid
  FROM payment_records
  WHERE status='SUCCESS'
  GROUP BY bill_id
) p ON p.bill_id=b.bill_id
LEFT JOIN (
  SELECT student_id, term_code, SUM(amount) AS amount
  FROM scholarships
  GROUP BY student_id, term_code
) sch ON sch.student_id=b.student_id AND sch.term_code=b.term_code
WHERE b.student_id=?
ORDER BY b.term_code;
`
	rows, err := s.db.Query(q, studentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []TuitionRow
	for rows.Next() {
		var r TuitionRow
		if err := rows.Scan(
			&r.BillID, &r.StudentID, &r.TermCode, &r.AmountDue,
			&r.Paid, &r.Scholarship, &r.Balance, &r.GeneratedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ===== 选课/退课（Redis 锁 + 事件发 Redis/Kafka/RabbitMQ） =====

type enrollEvent struct {
	Type      string    `json:"type"` // enrolled / waitlisted / dropped / promoted / duplicate
	StudentID int64     `json:"student_id"`
	SectionID int64     `json:"section_id"`
	Status    string    `json:"status"`
	At        time.Time `json:"at"`
}

func (s *Store) publish(ctx context.Context, ev enrollEvent) {
	payload, _ := json.Marshal(ev)

	// Redis Stream
	_ = s.rdb.XAdd(ctx, &redis.XAddArgs{
		Stream: "enroll_events",
		Values: map[string]any{
			"type":       ev.Type,
			"student_id": ev.StudentID,
			"section_id": ev.SectionID,
			"status":     ev.Status,
			"at":         ev.At.Format(time.RFC3339Nano),
			"json":       string(payload),
		},
	}).Err()

	// Kafka
	_, _, _ = s.kfkProd.SendMessage(&sarama.ProducerMessage{
		Topic: "enrollments",
		Value: sarama.ByteEncoder(payload),
	})

	// RabbitMQ
	_ = s.amqCh.PublishWithContext(ctx, "", "enroll.events", false, false, amqp.Publishing{
		ContentType: "application/json",
		Body:        payload,
	})
}

// Redis 分布式锁（按 section）
func (s *Store) acquireSecLock(ctx context.Context, sectionID, studentID int64) (bool, error) {
	// 锁粒度变细：课程 + 学生
	key := fmt.Sprintf("enroll:lock:%d:%d", sectionID, studentID)
	ok, err := s.rdb.SetNX(ctx, key, "1", 5*time.Second).Result()
	return ok, err
}

func (s *Store) releaseSecLock(ctx context.Context, sectionID, studentID int64) {
	key := fmt.Sprintf("enroll:lock:%d:%d", sectionID, studentID)
	_ = s.rdb.Del(ctx, key).Err()
}

func (s *Store) Enroll(studentID, sectionID int64) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	// 1️⃣ Redis 锁仍保留，用于跨实例保护
	ok, err := s.acquireSecLock(ctx, sectionID, studentID)
	if err != nil {
		return "", fmt.Errorf("redis lock error: %w", err)
	} else if !ok {
		return "busy_retry_later", nil
	}
	defer s.releaseSecLock(ctx, sectionID, studentID)

	// 2️⃣ 检查是否已选
	var exists int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM enrollments WHERE student_id=? AND section_id=?`,
		studentID, sectionID).Scan(&exists); err != nil {
		return "", err
	}
	if exists > 0 {
		return "already_enrolled", nil
	}

	// 3️⃣ 乐观更新：尝试占一个名额
	res, err := s.db.ExecContext(ctx,
		`UPDATE sections
         SET enrolled_count = enrolled_count + 1
         WHERE section_id = ? AND enrolled_count < capacity;`, sectionID)
	if err != nil {
		return "", err
	}
	rows, _ := res.RowsAffected()
	if rows == 0 {
		// 容量已满，插入 waitlist
		_, _ = s.db.ExecContext(ctx,
			`INSERT IGNORE INTO waitlist(student_id, section_id, created_at)
             VALUES (?, ?, NOW())`, studentID, sectionID)
		go s.publish(context.Background(), enrollEvent{
			Type: "waitlisted", StudentID: studentID, SectionID: sectionID,
			Status: "WAITLISTED", At: time.Now(),
		})
		return "waitlisted", nil
	}

	// 4️⃣ 成功抢到名额
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO enrollments(student_id, section_id, status)
         VALUES (?,?, 'CONFIRMED')`, studentID, sectionID)
	if err != nil {
		return "", err
	}

	go s.publish(context.Background(), enrollEvent{
		Type: "enrolled", StudentID: studentID, SectionID: sectionID,
		Status: "CONFIRMED", At: time.Now(),
	})
	return "enrolled", nil
}

func (s *Store) Drop(studentID, sectionID int64) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if ok, err := s.acquireSecLock(ctx, sectionID, studentID); err != nil {
		return "", fmt.Errorf("redis lock error: %w", err)
	} else if !ok {
		return "busy_retry_later", nil
	}
	defer s.releaseSecLock(ctx, sectionID, studentID)

	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()

	_, _ = tx.ExecContext(ctx, `DELETE FROM enrollments WHERE student_id=? AND section_id=?`, studentID, sectionID)

	if _, err := tx.ExecContext(ctx, `SELECT capacity FROM sections WHERE section_id=? FOR UPDATE`, sectionID); err != nil {
		return "", err
	}

	var nextID sql.NullInt64
	if err := tx.QueryRowContext(ctx,
		`SELECT student_id FROM waitlist WHERE section_id=? ORDER BY created_at ASC, student_id ASC LIMIT 1`,
		sectionID,
	).Scan(&nextID); err != nil && err != sql.ErrNoRows {
		return "", err
	}

	status := "dropped"
	if nextID.Valid {
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM waitlist WHERE student_id=? AND section_id=?`, nextID.Int64, sectionID); err != nil {
			return "", err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO enrollments(student_id, section_id, status) VALUES (?,?, 'CONFIRMED')`,
			nextID.Int64, sectionID); err != nil {
			return "", err
		}
		status = "dropped_and_promoted"
	}

	if err := tx.Commit(); err != nil {
		return "", err
	}

	now := time.Now()
	go s.publish(context.Background(), enrollEvent{
		Type: "dropped", StudentID: studentID, SectionID: sectionID, Status: "DROPPED", At: now,
	})
	if nextID.Valid {
		go s.publish(context.Background(), enrollEvent{
			Type: "promoted", StudentID: nextID.Int64, SectionID: sectionID, Status: "CONFIRMED", At: now,
		})
	}
	return status, nil
}

// ===== 缴费（Kafka 事件） =====

type paymentEvent struct {
	Type      string    `json:"type"` // payment_success
	BillID    int64     `json:"bill_id"`
	StudentID int64     `json:"student_id"`
	Amount    float64   `json:"amount"`
	At        time.Time `json:"at"`
	Status    string    `json:"status"` // SUCCESS
}

type PayResult struct {
	PaymentID int64   `json:"payment_id"`
	BillID    int64   `json:"bill_id"`
	StudentID int64   `json:"student_id"`
	Amount    float64 `json:"amount"`
	Status    string  `json:"status"`
	At        string  `json:"at"`
}

// Pay：学生/管理员缴费；写入 payment_records（含 student_id）并发 Kafka 事件
// Pay：学生/管理员缴费；写入 payment_records（含 student_id）并发 Kafka 事件
func (s *Store) Pay(token string, billID int64, amount float64) (PayResult, error) {
	// 1) 鉴权
	sess, err := s.mustRole(token, "student", "admin")
	if err != nil {
		return PayResult{}, err
	}
	if billID <= 0 || amount <= 0 {
		return PayResult{}, fmt.Errorf("参数错误：bill_id/amount")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 2) 读账单并锁行
	var billStudentID int64
	var amountDue, paid, scholarship float64
	if err := s.db.QueryRowContext(ctx, `
        SELECT b.student_id, b.amount_due,
               IFNULL(p.paid,0), IFNULL(sch.amount,0)
        FROM tuition_bills b
        LEFT JOIN (
            SELECT bill_id, SUM(amount_paid) AS paid
            FROM payment_records
            WHERE status='SUCCESS'
            GROUP BY bill_id
        ) p ON p.bill_id=b.bill_id
        LEFT JOIN (
            SELECT student_id, term_code, SUM(amount) AS amount
            FROM scholarships
            GROUP BY student_id, term_code
        ) sch ON sch.student_id=b.student_id AND sch.term_code=b.term_code
        WHERE b.bill_id=?`, billID).Scan(&billStudentID, &amountDue, &paid, &scholarship); err != nil {
		if err == sql.ErrNoRows {
			return PayResult{}, fmt.Errorf("账单不存在")
		}
		return PayResult{}, err
	}

	// 学生只能付自己的账单
	if sess.Role == "student" && sess.UserID != billStudentID {
		return PayResult{}, fmt.Errorf("只能支付自己的账单")
	}

	// 截断超额
	balance := amountDue - paid - scholarship
	if balance <= 0 {
		return PayResult{}, fmt.Errorf("该账单已结清")
	}
	if amount > balance {
		amount = balance
	}

	// 3) 写流水 —— 显式写入 method 列
	const payMethod = "ONLINE" // 你也可以改成 "APP" / "CASH" / "WECHAT" 等
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return PayResult{}, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
        INSERT INTO payment_records(bill_id, student_id, amount_paid, status, paid_at, method)
        VALUES (?,?,?,?, NOW(), ?)`,
		billID, billStudentID, amount, "SUCCESS", payMethod)
	if err != nil {
		return PayResult{}, err
	}
	paymentID, _ := res.LastInsertId()

	if err := tx.Commit(); err != nil {
		return PayResult{}, err
	}

	// 4) Kafka 事件
	ev := paymentEvent{
		Type:      "payment_success",
		BillID:    billID,
		StudentID: billStudentID,
		Amount:    amount,
		At:        time.Now(),
		Status:    "SUCCESS",
	}
	payload, _ := json.Marshal(ev)
	_, _, _ = s.kfkProd.SendMessage(&sarama.ProducerMessage{
		Topic: "tuition.payments",
		Value: sarama.ByteEncoder(payload),
	})
	fmt.Printf("💰 Payment event sent to Kafka: bill=%d amount=%.2f\n", billID, amount)

	return PayResult{
		PaymentID: paymentID,
		BillID:    billID,
		StudentID: billStudentID,
		Amount:    amount,
		Status:    "SUCCESS",
		At:        time.Now().Format("2006-01-02 15:04:05"),
	}, nil
}

// ===== 会话 & 登录（Redis 保存会话） =====

type Session struct {
	UserID int64  `json:"user_id"`
	Role   string `json:"role"` // student / teacher / admin
	Name   string `json:"name"`
}

func (s *Store) Login(userID int64, password string) (string, Session, error) {
	var role, name, hash string
	err := s.db.QueryRow(`SELECT role, display_name, password_hash FROM users WHERE user_id=?`, userID).
		Scan(&role, &name, &hash)
	if err == sql.ErrNoRows {
		return "", Session{}, fmt.Errorf("用户不存在")
	}
	if err != nil {
		return "", Session{}, err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return "", Session{}, fmt.Errorf("密码错误")
	}

	token := fmt.Sprintf("%d:%d", userID, time.Now().UnixNano())
	sess := Session{UserID: userID, Role: role, Name: name}

	val, _ := json.Marshal(sess)
	if err := s.rdb.Set(context.Background(), "sess:"+token, val, 24*time.Hour).Err(); err != nil {
		return "", Session{}, fmt.Errorf("写入会话失败: %w", err)
	}
	return token, sess, nil
}

func (s *Store) getSession(token string) (*Session, error) {
	if strings.TrimSpace(token) == "" {
		return nil, fmt.Errorf("未登录")
	}
	str, err := s.rdb.Get(context.Background(), "sess:"+token).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return nil, fmt.Errorf("会话已失效，请重新登录")
		}
		return nil, err
	}
	var sess Session
	if e := json.Unmarshal([]byte(str), &sess); e != nil {
		return nil, e
	}
	_ = s.rdb.Expire(context.Background(), "sess:"+token, 24*time.Hour).Err()
	return &sess, nil
}
func (s *Store) Logout(token string) {
	_ = s.rdb.Del(context.Background(), "sess:"+token).Err()
}
func (s *Store) mustRole(token string, allowed ...string) (*Session, error) {
	sess, err := s.getSession(token)
	if err != nil {
		return nil, err
	}
	if len(allowed) == 0 {
		return sess, nil
	}
	for _, r := range allowed {
		if sess.Role == r {
			return sess, nil
		}
	}
	return nil, fmt.Errorf("权限不足：需要 %v，当前是 %s", allowed, sess.Role)
}

// ===== 修改密码 =====

func (s *Store) ChangePassword(token, oldPwd, newPwd string) error {
	if strings.TrimSpace(newPwd) == "" {
		return fmt.Errorf("新密码不能为空")
	}
	if len(newPwd) < 6 {
		return fmt.Errorf("新密码至少 6 位")
	}
	_, err := s.mustRole(token, "student", "teacher", "admin")
	if err != nil {
		return err
	}
	var hash string
	sess, _ := s.getSession(token)
	if err := s.db.QueryRow(`SELECT password_hash FROM users WHERE user_id=?`, sess.UserID).Scan(&hash); err != nil {
		if err == sql.ErrNoRows {
			return fmt.Errorf("用户不存在")
		}
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(oldPwd)) != nil {
		return fmt.Errorf("旧密码不正确")
	}
	newHash, err := bcrypt.GenerateFromPassword([]byte(newPwd), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("生成密码失败: %w", err)
	}
	if _, err := s.db.Exec(`UPDATE users SET password_hash=? WHERE user_id=?`, string(newHash), sess.UserID); err != nil {
		return err
	}
	return nil
}
