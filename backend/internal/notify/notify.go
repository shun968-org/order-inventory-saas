// Package notify は、出荷遅延と与信超過をテナントの管理者にメールで知らせる。
package notify

import (
	"context"
	"fmt"
	"log/slog"
	"mime"
	"net/smtp"
	"os"
	"strings"
)

// DelayedShipment は出荷希望日を過ぎてまだ出荷されていない明細が残る受注。
type DelayedShipment struct {
	OrderID         string
	OrderNo         string
	CustomerName    string
	RequestedShipOn string
	Remaining       int64
}

// CreditExceededCustomer は未回収残高が与信限度額を超える取引先。
type CreditExceededCustomer struct {
	CustomerID  string
	Code        string
	Name        string
	Outstanding int64
	CreditLimit int64
}

// Store は通知の対象と送り先を返す境界。
type Store interface {
	// ListTenants は通知の対象にするテナントの ID を返す。
	ListTenants(ctx context.Context) ([]string, error)
	// ListAdminEmails はテナントの有効な管理者のメールを返す。
	ListAdminEmails(ctx context.Context, tenantID string) ([]string, error)
	// ListDelayedShipments は出荷遅延の受注を返す。today は "YYYY-MM-DD"(UTC)。
	ListDelayedShipments(ctx context.Context, tenantID, today string) ([]DelayedShipment, error)
	// ListCreditExceededCustomers は与信超過の取引先を返す。
	ListCreditExceededCustomers(ctx context.Context, tenantID string) ([]CreditExceededCustomer, error)
}

// Mailer はメールを送る境界。
type Mailer interface {
	Send(ctx context.Context, to []string, subject, body string) error
}

// SMTPMailer は認証なしの SMTP でメールを送る(ローカルの Mailpit など)。
type SMTPMailer struct {
	Addr string
	From string
}

// Send は UTF-8 のテキストメールを送る。件名は RFC 2047 でエンコードする。
func (m SMTPMailer) Send(ctx context.Context, to []string, subject, body string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(to) == 0 {
		return nil
	}
	msg := buildMessage(m.From, to, subject, body)
	if err := smtp.SendMail(m.Addr, nil, m.From, to, msg); err != nil {
		return fmt.Errorf("メールを送れない: %w", err)
	}
	return nil
}

// buildMessage は UTF-8 のテキストメールの MIME メッセージを組み立てる。
// 行末は SMTP に合わせて CRLF にする。
func buildMessage(from string, to []string, subject, body string) []byte {
	var b strings.Builder
	b.WriteString("From: " + from + "\r\n")
	b.WriteString("To: " + strings.Join(to, ", ") + "\r\n")
	b.WriteString("Subject: " + mime.QEncoding.Encode("UTF-8", subject) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\r\n")
	b.WriteString("\r\n")
	body = strings.ReplaceAll(body, "\r\n", "\n")
	b.WriteString(strings.ReplaceAll(body, "\n", "\r\n"))
	return []byte(b.String())
}

// NoopMailer はメールを送らずにログだけを残す。
type NoopMailer struct{}

// Send は送らずにログを残す。
func (NoopMailer) Send(_ context.Context, to []string, subject, _ string) error {
	slog.Info("メールを送らない(SMTP_ADDR が空)", "to", to, "subject", subject)
	return nil
}

// NewMailerFromEnv は環境変数から Mailer を作る。
// SMTP_ADDR が空なら NoopMailer を返す。送信元は MAIL_FROM を使う。
func NewMailerFromEnv() Mailer {
	addr := strings.TrimSpace(os.Getenv("SMTP_ADDR"))
	if addr == "" {
		return NoopMailer{}
	}
	from := strings.TrimSpace(os.Getenv("MAIL_FROM"))
	if from == "" {
		from = "noreply@example.com"
	}
	return SMTPMailer{Addr: addr, From: from}
}
