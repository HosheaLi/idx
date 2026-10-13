// Package auth 提供会话的签发与校验。
package auth

import (
	"errors"
	"time"

	"github.com/HosheaLi/idx/internal/store"
)

// tokenTTL 是 token 的固定有效期，不导出。
const tokenTTL = 15 * time.Minute

// ErrExpired 表示 token 已过期。
var ErrExpired = errors.New("token expired")

// Token 是一次签发的结果。
type Token struct {
	Value     string
	ExpiresAt time.Time
}

// Session 是校验后的会话视图。
type Session struct {
	UserID string
	Token  Token
}

// Issuer 负责签发与校验。
type Issuer struct {
	store store.Store
	now   func() time.Time
}

// Issue 为 userID 签发一个 token。
func Issue(userID string) (Token, error) {
	return Token{}, nil
}

// Verify 校验 token 文本。
func (i *Issuer) Verify(t string) (Session, error) {
	return Session{}, nil
}

// revoke 是内部实现，不导出。
func revoke(id string) error {
	return nil
}
