package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

// Unified response error codes.
const (
	CodeOK            = 0
	CodeInvalidParam  = 1001 // 参数校验失败
	CodeNotFound      = 1002 // 资源不存在
	CodeConflict      = 1003 // 冲突（运单号重复等）
	CodeShelfDisabled = 1004 // 货架未启用
	CodeShelfFull     = 1005 // 货架容量不足
	CodePickupInvalid = 1006 // 取件码无效
	CodeAlreadyPicked = 1007 // 包裹已取件
	CodeBadTransition = 1008 // 状态流转非法
	CodeInternal      = 2001 // 内部错误
)

// Response 统一返回结构
type Response struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// Page 分页结果包装
type Page struct {
	List     any   `json:"list"`
	Total    int64 `json:"total"`
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
}

// appError 携带业务错误码
type appError struct {
	code int
	msg  string
}

func (e *appError) Error() string { return e.msg }

// errf 构造业务错误
func errf(code int, format string, args ...any) *appError {
	return &appError{code: code, msg: fmt.Sprintf(format, args...)}
}

// asAppError 提取 appError，非业务错误归为内部错误
func asAppError(err error) *appError {
	var ae *appError
	if errors.As(err, &ae) {
		return ae
	}
	return &appError{code: CodeInternal, msg: "internal error"}
}

// httpStatus 将错误码映射为 HTTP 状态码
func httpStatus(code int) int {
	switch code {
	case CodeOK:
		return http.StatusOK
	case CodeInvalidParam:
		return http.StatusBadRequest
	case CodeNotFound:
		return http.StatusNotFound
	case CodeConflict, CodeShelfFull, CodeAlreadyPicked, CodeBadTransition:
		return http.StatusConflict
	case CodeShelfDisabled, CodePickupInvalid:
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeOK(w http.ResponseWriter, data any) {
	writeJSON(w, http.StatusOK, Response{Code: CodeOK, Message: "ok", Data: data})
}

func writeError(w http.ResponseWriter, err error) {
	ae := asAppError(err)
	writeJSON(w, httpStatus(ae.code), Response{Code: ae.code, Message: ae.msg})
}

func writeErrCode(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, httpStatus(code), Response{Code: code, Message: msg})
}

// decodeJSON 解析并校验请求体
func decodeJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return errf(CodeInvalidParam, "invalid json body: %v", err)
	}
	return nil
}
