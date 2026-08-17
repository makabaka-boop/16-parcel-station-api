package app

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// =============================================================================
// Notify templates
// =============================================================================

func notifyTemplateCols() string {
	return "id,code,name,type,channel,title,content,enabled,archived,created_at,updated_at"
}

func scanNotifyTemplate(s scanner) (*NotifyTemplate, error) {
	t := &NotifyTemplate{}
	var enabled, archived int
	var created, updated string
	if err := s.Scan(&t.ID, &t.Code, &t.Name, &t.Type, &t.Channel, &t.Title, &t.Content, &enabled, &archived, &created, &updated); err != nil {
		return nil, err
	}
	t.Enabled = enabled != 0
	t.Archived = archived != 0
	t.CreatedAt = parseTS(created)
	t.UpdatedAt = parseTS(updated)
	return t, nil
}

func getNotifyTemplateByID(ctx context.Context, db DBTX, id int64) (*NotifyTemplate, error) {
	return scanNotifyTemplate(db.QueryRowContext(ctx, fmt.Sprintf(`SELECT %s FROM notify_templates WHERE id=?`, notifyTemplateCols()), id))
}

func getNotifyTemplateByCode(ctx context.Context, db DBTX, code string) (*NotifyTemplate, error) {
	return scanNotifyTemplate(db.QueryRowContext(ctx, fmt.Sprintf(`SELECT %s FROM notify_templates WHERE code=?`, notifyTemplateCols()), code))
}

// getEnabledNotifyTemplateByType 取指定类型启用的通知模板（取首个）
func getEnabledNotifyTemplateByType(ctx context.Context, db DBTX, typ string) (*NotifyTemplate, error) {
	return scanNotifyTemplate(db.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT %s FROM notify_templates WHERE type=? AND enabled=1 AND archived=0 ORDER BY id ASC LIMIT 1`, notifyTemplateCols()), typ))
}

func createNotifyTemplate(ctx context.Context, db DBTX, t *NotifyTemplate) error {
	now := nowTS()
	res, err := db.ExecContext(ctx,
		`INSERT INTO notify_templates(code,name,type,channel,title,content,enabled,archived,created_at,updated_at) VALUES(?,?,?,?,?,?,?,0,?,?)`,
		t.Code, t.Name, t.Type, t.Channel, t.Title, t.Content, boolToInt(t.Enabled), now, now)
	if err != nil {
		return err
	}
	t.ID, _ = res.LastInsertId()
	t.Archived = false
	t.CreatedAt = parseTS(now)
	t.UpdatedAt = t.CreatedAt
	return nil
}

func updateNotifyTemplate(ctx context.Context, db DBTX, t *NotifyTemplate) error {
	now := nowTS()
	res, err := db.ExecContext(ctx,
		`UPDATE notify_templates SET code=?,name=?,type=?,channel=?,title=?,content=?,enabled=?,updated_at=? WHERE id=? AND archived=0`,
		t.Code, t.Name, t.Type, t.Channel, t.Title, t.Content, boolToInt(t.Enabled), now, t.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNoRows
	}
	t.UpdatedAt = parseTS(now)
	return nil
}

func archiveNotifyTemplate(ctx context.Context, db DBTX, id int64) error {
	return archiveByIDSQL(ctx, db, "notify_templates", id)
}

func listNotifyTemplates(ctx context.Context, db DBTX, typ string, page, pageSize int) ([]*NotifyTemplate, int64, error) {
	cond := "archived=0"
	args := []any{}
	if typ != "" {
		cond += " AND type=?"
		args = append(args, typ)
	}
	return paginatedList(ctx, db,
		fmt.Sprintf(`SELECT COUNT(*) FROM notify_templates WHERE %s`, cond), args,
		fmt.Sprintf(`SELECT %s FROM notify_templates WHERE %s ORDER BY id ASC LIMIT ? OFFSET ?`, notifyTemplateCols(), cond),
		append(args, pageSize, (page-1)*pageSize), scanNotifyTemplate)
}

// =============================================================================
// Notify tasks
// =============================================================================

func notifyTaskCols() string {
	return "t.id,t.parcel_id,t.template_id,t.type,t.channel,t.title,t.content,t.status,t.fail_reason,t.retry_count,t.notify_date,t.sent_at,t.operator,t.waybill_no,t.recipient_name,t.recipient_phone,t.created_at,t.updated_at"
}

func scanNotifyTask(s scanner) (*NotifyTask, error) {
	t := &NotifyTask{}
	var failReason, sentAt, operator sql.NullString
	var created, updated string
	if err := s.Scan(
		&t.ID, &t.ParcelID, &t.TemplateID, &t.Type, &t.Channel, &t.Title, &t.Content, &t.Status, &failReason,
		&t.RetryCount, &t.NotifyDate, &sentAt, &operator, &t.WaybillNo, &t.RecipientName, &t.RecipientPhone, &created, &updated,
	); err != nil {
		return nil, err
	}
	t.FailReason = failReason.String
	if sentAt.Valid && sentAt.String != "" {
		ts := parseTS(sentAt.String)
		t.SentAt = &ts
	}
	t.Operator = operator.String
	t.CreatedAt = parseTS(created)
	t.UpdatedAt = parseTS(updated)
	return t, nil
}

func getNotifyTaskByID(ctx context.Context, db DBTX, id int64) (*NotifyTask, error) {
	q := fmt.Sprintf(`SELECT %s FROM notify_tasks t WHERE t.id=?`, notifyTaskCols())
	return scanNotifyTask(db.QueryRowContext(ctx, q, id))
}

// notifyTaskInput 通知任务写入参数
type notifyTaskInput struct {
	parcelID       int64
	templateID     int64
	typ            string
	channel        string
	title          string
	content        string
	waybillNo      string
	recipientName  string
	recipientPhone string
	operator       string
}

// insertNotifyTask 插入通知任务，notify_date 取当日。若同一包裹同一类型当日已存在（UNIQUE 约束），
// 返回的错误经 errIsUniqueViolation 判定为 true，由调用方决定忽略或报冲突。
func insertNotifyTask(ctx context.Context, db DBTX, in notifyTaskInput) (*NotifyTask, error) {
	now := nowTS()
	date := todayDate()
	res, err := db.ExecContext(ctx,
		`INSERT INTO notify_tasks(parcel_id,template_id,type,channel,title,content,status,fail_reason,retry_count,notify_date,sent_at,operator,waybill_no,recipient_name,recipient_phone,created_at,updated_at)
		 VALUES(?,?,?,?,?,?,'pending','',0,?,NULL,?,?,?,?,?,?)`,
		in.parcelID, in.templateID, in.typ, in.channel, in.title, in.content, date, in.operator,
		in.waybillNo, in.recipientName, in.recipientPhone, now, now)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &NotifyTask{
		ID: id, ParcelID: in.parcelID, TemplateID: in.templateID, Type: in.typ, Channel: in.channel,
		Title: in.title, Content: in.content, Status: NotifyStatusPending, RetryCount: 0,
		NotifyDate: date, Operator: in.operator, WaybillNo: in.waybillNo, RecipientName: in.recipientName,
		RecipientPhone: in.recipientPhone, CreatedAt: parseTS(now), UpdatedAt: parseTS(now),
	}, nil
}

// notifyTaskFilter 通知任务列表筛选条件
type notifyTaskFilter struct {
	ParcelID   int64
	Type       string
	Status     string
	NotifyDate string // YYYY-MM-DD
}

func listNotifyTasks(ctx context.Context, db DBTX, f notifyTaskFilter, page, pageSize int) ([]*NotifyTask, int64, error) {
	var (
		sb   strings.Builder
		args []any
	)
	sb.WriteString("1=1")
	if f.ParcelID != 0 {
		sb.WriteString(" AND t.parcel_id=?")
		args = append(args, f.ParcelID)
	}
	if f.Type != "" {
		sb.WriteString(" AND t.type=?")
		args = append(args, f.Type)
	}
	if f.Status != "" {
		sb.WriteString(" AND t.status=?")
		args = append(args, f.Status)
	}
	if f.NotifyDate != "" {
		sb.WriteString(" AND t.notify_date=?")
		args = append(args, f.NotifyDate)
	}
	cond := sb.String()

	var total int64
	if err := db.QueryRowContext(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM notify_tasks t WHERE %s`, cond), args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, pageSize, (page-1)*pageSize)
	rows, err := db.QueryContext(ctx,
		fmt.Sprintf(`SELECT %s FROM notify_tasks t WHERE %s ORDER BY t.id DESC LIMIT ? OFFSET ?`, notifyTaskCols(), cond), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []*NotifyTask
	for rows.Next() {
		t, err := scanNotifyTask(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, t)
	}
	return out, total, rows.Err()
}

// resendNotifyTask 手动补发：将任务重置为待发送，清空失败原因与发送时间（retry_count 保留）
func resendNotifyTask(ctx context.Context, db DBTX, id int64) error {
	res, err := db.ExecContext(ctx,
		`UPDATE notify_tasks SET status='pending',fail_reason='',sent_at=NULL,updated_at=? WHERE id=?`,
		nowTS(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNoRows
	}
	return nil
}

// updateNotifyTaskResult 登记发送结果：更新任务状态、失败原因、发送时间，失败时 retry_count+1
func updateNotifyTaskResult(ctx context.Context, db DBTX, id int64, status, reason string) error {
	now := nowTS()
	retryInc := 0
	if status == NotifyStatusFailed {
		retryInc = 1
	}
	res, err := db.ExecContext(ctx,
		`UPDATE notify_tasks SET status=?,fail_reason=?,sent_at=?,retry_count=retry_count+?,updated_at=? WHERE id=?`,
		status, reason, now, retryInc, now, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNoRows
	}
	return nil
}

// =============================================================================
// Send records
// =============================================================================

func insertNotifySendRecord(ctx context.Context, db DBTX, rec *NotifySendRecord) error {
	now := nowTS()
	if rec.SentAt == nil {
		t := parseTS(now)
		rec.SentAt = &t
	}
	res, err := db.ExecContext(ctx,
		`INSERT INTO notify_send_records(task_id,parcel_id,channel,phone,status,reason,attempt,sent_at,created_at) VALUES(?,?,?,?,?,?,?,?,?)`,
		rec.TaskID, rec.ParcelID, rec.Channel, rec.Phone, rec.Status, rec.Reason, rec.Attempt, formatTS(*rec.SentAt), now)
	if err != nil {
		return err
	}
	rec.ID, _ = res.LastInsertId()
	rec.CreatedAt = parseTS(now)
	return nil
}

func countNotifySendRecords(ctx context.Context, db DBTX, taskID int64) (int, error) {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM notify_send_records WHERE task_id=?`, taskID).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

func notifySendRecordCols() string {
	return "r.id,r.task_id,r.parcel_id,r.channel,r.phone,r.status,r.reason,r.attempt,r.sent_at,r.created_at"
}

func listNotifySendRecords(ctx context.Context, db DBTX, taskID, parcelID int64, page, pageSize int) ([]*NotifySendRecord, int64, error) {
	var (
		sb   strings.Builder
		args []any
	)
	sb.WriteString("1=1")
	if taskID != 0 {
		sb.WriteString(" AND r.task_id=?")
		args = append(args, taskID)
	}
	if parcelID != 0 {
		sb.WriteString(" AND r.parcel_id=?")
		args = append(args, parcelID)
	}
	cond := sb.String()

	var total int64
	if err := db.QueryRowContext(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM notify_send_records r WHERE %s`, cond), args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, pageSize, (page-1)*pageSize)
	rows, err := db.QueryContext(ctx,
		fmt.Sprintf(`SELECT %s FROM notify_send_records r WHERE %s ORDER BY r.id DESC LIMIT ? OFFSET ?`, notifySendRecordCols(), cond), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []*NotifySendRecord
	for rows.Next() {
		r := &NotifySendRecord{}
		var reason, sentAt sql.NullString
		var created string
		if err := rows.Scan(&r.ID, &r.TaskID, &r.ParcelID, &r.Channel, &r.Phone, &r.Status, &reason, &r.Attempt, &sentAt, &created); err != nil {
			return nil, 0, err
		}
		r.Reason = reason.String
		if sentAt.Valid && sentAt.String != "" {
			t := parseTS(sentAt.String)
			r.SentAt = &t
		}
		r.CreatedAt = parseTS(created)
		out = append(out, r)
	}
	return out, total, rows.Err()
}

// =============================================================================
// Reminder candidates（超时未取待提醒包裹）
// =============================================================================

// reminderCandidate 超时未取且当日尚未生成提醒任务的包裹
type reminderCandidate struct {
	ID             int64
	WaybillNo      string
	RecipientName  string
	RecipientPhone string
}

// listReminderCandidates 查询入库超过 overdueHours 仍未取件（待取或滞留）、且当日无提醒任务的包裹
func listReminderCandidates(ctx context.Context, db DBTX, overdueHours int, limit int) ([]reminderCandidate, error) {
	modifier := fmt.Sprintf("-%d hours", overdueHours)
	q := `SELECT p.id,p.waybill_no,p.recipient_name,p.recipient_phone
		FROM parcels p
		WHERE p.archived=0 AND p.status IN ('stored','stranded')
		  AND p.stored_at < datetime('now', ?)
		  AND NOT EXISTS (
			SELECT 1 FROM notify_tasks t WHERE t.parcel_id=p.id AND t.type='reminder' AND t.notify_date=date('now')
		  )
		ORDER BY p.id ASC LIMIT ?`
	rows, err := db.QueryContext(ctx, q, modifier, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []reminderCandidate
	for rows.Next() {
		var c reminderCandidate
		if err := rows.Scan(&c.ID, &c.WaybillNo, &c.RecipientName, &c.RecipientPhone); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
