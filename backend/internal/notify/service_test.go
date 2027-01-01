package notify

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// fakeStore は Service の単体テストで使う Store のフェイク。
type fakeStore struct {
	tenants    []string
	emails     map[string][]string
	delayed    map[string][]DelayedShipment
	exceeded   map[string][]CreditExceededCustomer
	delayedDay map[string]string // テナントごとに渡された today

	emailCalls int
	err        error
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		emails:     map[string][]string{},
		delayed:    map[string][]DelayedShipment{},
		exceeded:   map[string][]CreditExceededCustomer{},
		delayedDay: map[string]string{},
	}
}

func (f *fakeStore) ListTenants(context.Context) ([]string, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.tenants, nil
}

func (f *fakeStore) ListAdminEmails(_ context.Context, tenantID string) ([]string, error) {
	f.emailCalls++
	if f.err != nil {
		return nil, f.err
	}
	return f.emails[tenantID], nil
}

func (f *fakeStore) ListDelayedShipments(_ context.Context, tenantID, today string) ([]DelayedShipment, error) {
	f.delayedDay[tenantID] = today
	if f.err != nil {
		return nil, f.err
	}
	return f.delayed[tenantID], nil
}

func (f *fakeStore) ListCreditExceededCustomers(_ context.Context, tenantID string) ([]CreditExceededCustomer, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.exceeded[tenantID], nil
}

// sentMail はフェイクの Mailer が受け取ったメール 1 通。
type sentMail struct {
	to      []string
	subject string
	body    string
}

// fakeMailer は Service の単体テストで使う Mailer のフェイク。
type fakeMailer struct {
	sent []sentMail
	err  error
}

func (f *fakeMailer) Send(_ context.Context, to []string, subject, body string) error {
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, sentMail{to: append([]string(nil), to...), subject: subject, body: body})
	return nil
}

func TestServiceRunSendsOneMailPerTenant(t *testing.T) {
	// Arrange: 日本時間の 2027-01-11 01:00 は UTC では 2027-01-10 16:00。
	store := newFakeStore()
	store.tenants = []string{"tenant-a", "tenant-b"}
	store.emails["tenant-a"] = []string{"a1@example.com", "a2@example.com"}
	store.emails["tenant-b"] = []string{"b1@example.com"}
	store.delayed["tenant-a"] = []DelayedShipment{
		{OrderID: "o1", OrderNo: "SO-202701-0001", CustomerName: "取引先A", RequestedShipOn: "2027-01-08", Remaining: 5},
	}
	store.exceeded["tenant-a"] = []CreditExceededCustomer{
		{CustomerID: "c1", Code: "C001", Name: "取引先A", Outstanding: 1200000, CreditLimit: 1000000},
	}
	store.exceeded["tenant-b"] = []CreditExceededCustomer{
		{CustomerID: "c2", Code: "C002", Name: "取引先B", Outstanding: 500, CreditLimit: 100},
	}
	mailer := &fakeMailer{}
	jst := time.FixedZone("JST", 9*60*60)
	svc := NewService(store, mailer, func() time.Time {
		return time.Date(2027, 1, 11, 1, 0, 0, 0, jst)
	})

	// Act
	result, err := svc.Run(context.Background())

	// Assert: テナントごとに 1 通、送り先はそのテナントの管理者全員。
	if err != nil {
		t.Fatalf("通知を実行できるはず: %v", err)
	}
	if result.Sent != 2 || result.DelayedShipments != 1 || result.CreditExceededCustomers != 2 {
		t.Fatalf("結果が違う: %+v", result)
	}
	if len(mailer.sent) != 2 {
		t.Fatalf("2 通送るはず: got %d", len(mailer.sent))
	}
	if store.delayedDay["tenant-a"] != "2027-01-10" || store.delayedDay["tenant-b"] != "2027-01-10" {
		t.Fatalf("今日は UTC の日付で渡すはず: %+v", store.delayedDay)
	}

	// Assert: テナント A のメールに両方の対象の要約が入る。
	mailA := mailer.sent[0]
	if strings.Join(mailA.to, ",") != "a1@example.com,a2@example.com" {
		t.Fatalf("テナント A の送り先が違う: %+v", mailA.to)
	}
	if !strings.Contains(mailA.subject, "出荷遅延 1 件") || !strings.Contains(mailA.subject, "与信超過 1 件") {
		t.Fatalf("件名に件数が入るはず: got %q", mailA.subject)
	}
	for _, want := range []string{"SO-202701-0001", "取引先A", "2027-01-08", "未出荷数量 5", "C001", "1200000", "1000000"} {
		if !strings.Contains(mailA.body, want) {
			t.Fatalf("本文に %q が入るはず: got %s", want, mailA.body)
		}
	}
	if strings.Contains(mailA.body, "@example.com") {
		t.Fatalf("本文にメールアドレスを入れないはず: got %s", mailA.body)
	}

	// Assert: テナント B のメールは与信超過だけ。
	mailB := mailer.sent[1]
	if strings.Join(mailB.to, ",") != "b1@example.com" {
		t.Fatalf("テナント B の送り先が違う: %+v", mailB.to)
	}
	if !strings.Contains(mailB.subject, "与信超過 1 件") || strings.Contains(mailB.subject, "出荷遅延") {
		t.Fatalf("件名が違う: got %q", mailB.subject)
	}
	if !strings.Contains(mailB.body, "C002") || strings.Contains(mailB.body, "SO-202701-0001") {
		t.Fatalf("テナント B の本文が違う: got %s", mailB.body)
	}
}

func TestServiceRunSkipsTenantWithoutTargets(t *testing.T) {
	// Arrange: 管理者はいるが、対象が無いテナント。
	store := newFakeStore()
	store.tenants = []string{"tenant-a"}
	store.emails["tenant-a"] = []string{"a1@example.com"}
	mailer := &fakeMailer{}
	svc := NewService(store, mailer, nil)

	// Act
	result, err := svc.Run(context.Background())

	// Assert
	if err != nil {
		t.Fatalf("通知を実行できるはず: %v", err)
	}
	if result.Sent != 0 || result.DelayedShipments != 0 || result.CreditExceededCustomers != 0 {
		t.Fatalf("結果が違う: %+v", result)
	}
	if len(mailer.sent) != 0 {
		t.Fatalf("対象が無ければ送らないはず: got %d", len(mailer.sent))
	}
	if store.emailCalls != 0 {
		t.Fatalf("対象が無ければ送り先も引かないはず: got %d", store.emailCalls)
	}
}

func TestServiceRunSkipsTenantWithoutAdminEmails(t *testing.T) {
	// Arrange: 対象はあるが、有効な管理者がいないテナント。
	store := newFakeStore()
	store.tenants = []string{"tenant-a"}
	store.delayed["tenant-a"] = []DelayedShipment{{OrderID: "o1", OrderNo: "SO-1"}}
	store.exceeded["tenant-a"] = []CreditExceededCustomer{{CustomerID: "c1", Code: "C001"}}
	mailer := &fakeMailer{}
	svc := NewService(store, mailer, nil)

	// Act
	result, err := svc.Run(context.Background())

	// Assert: 送り先が無いので送らず、対象の件数だけ数える。
	if err != nil {
		t.Fatalf("通知を実行できるはず: %v", err)
	}
	if result.Sent != 0 || result.DelayedShipments != 1 || result.CreditExceededCustomers != 1 {
		t.Fatalf("結果が違う: %+v", result)
	}
	if len(mailer.sent) != 0 {
		t.Fatalf("送り先が無ければ送らないはず: got %d", len(mailer.sent))
	}
}

func TestServiceRunPropagatesErrors(t *testing.T) {
	// Arrange: Store のエラー。
	storeErr := errors.New("DB が落ちた")
	store := newFakeStore()
	store.err = storeErr
	svc := NewService(store, &fakeMailer{}, nil)

	// Act
	_, err := svc.Run(context.Background())

	// Assert
	if !errors.Is(err, storeErr) {
		t.Fatalf("Store のエラーを包むはず: got %v", err)
	}

	// Arrange: Mailer のエラー。
	mailErr := errors.New("SMTP が落ちた")
	store = newFakeStore()
	store.tenants = []string{"tenant-a"}
	store.emails["tenant-a"] = []string{"a1@example.com"}
	store.exceeded["tenant-a"] = []CreditExceededCustomer{{CustomerID: "c1", Code: "C001"}}
	svc = NewService(store, &fakeMailer{err: mailErr}, nil)

	// Act
	_, err = svc.Run(context.Background())

	// Assert
	if !errors.Is(err, mailErr) {
		t.Fatalf("Mailer のエラーを包むはず: got %v", err)
	}
}

func TestBuildMessageEncodesSubjectAndBody(t *testing.T) {
	// Arrange
	from := "noreply@example.com"
	to := []string{"a1@example.com", "a2@example.com"}
	subject := "【通知】出荷遅延 1 件 (2027-01-10)"
	body := "■ 出荷遅延\n- 受注番号 SO-1\n"

	// Act
	raw := string(buildMessage(from, to, subject, body))

	// Assert: ヘッダーは RFC 2047 でエンコードされ、本文は UTF-8 のテキストで CRLF。
	lines := strings.SplitN(raw, "\r\n\r\n", 2)
	if len(lines) != 2 {
		t.Fatalf("ヘッダーと本文が CRLF で区切られるはず: got %q", raw)
	}
	header := lines[0]
	if !strings.HasPrefix(header, "From: noreply@example.com\r\n") {
		t.Fatalf("From ヘッダーが違う: got %q", header)
	}
	if !strings.Contains(header, "To: a1@example.com, a2@example.com\r\n") {
		t.Fatalf("To ヘッダーが違う: got %q", header)
	}
	if !strings.Contains(header, "Subject: =?UTF-8?") {
		t.Fatalf("Subject は RFC 2047 でエンコードするはず: got %q", header)
	}
	if strings.Contains(header, "出荷遅延") {
		t.Fatalf("Subject ヘッダーに生の日本語を入れないはず: got %q", header)
	}
	if !strings.Contains(header, "Content-Type: text/plain; charset=UTF-8\r\n") {
		t.Fatalf("Content-Type が違う: got %q", header)
	}
	if lines[1] != "■ 出荷遅延\r\n- 受注番号 SO-1\r\n" {
		t.Fatalf("本文が違う: got %q", lines[1])
	}
}

func TestNewMailerFromEnv(t *testing.T) {
	// Arrange & Act: SMTP_ADDR が空なら NoopMailer。
	t.Setenv("SMTP_ADDR", "")
	t.Setenv("MAIL_FROM", "")
	if _, ok := NewMailerFromEnv().(NoopMailer); !ok {
		t.Fatalf("SMTP_ADDR が空なら NoopMailer のはず: got %T", NewMailerFromEnv())
	}

	// Arrange & Act: SMTP_ADDR があれば SMTPMailer。
	t.Setenv("SMTP_ADDR", "localhost:1025")
	t.Setenv("MAIL_FROM", "noreply@example.com")
	m, ok := NewMailerFromEnv().(SMTPMailer)
	if !ok {
		t.Fatalf("SMTP_ADDR があれば SMTPMailer のはず: got %T", NewMailerFromEnv())
	}
	if m.Addr != "localhost:1025" || m.From != "noreply@example.com" {
		t.Fatalf("SMTPMailer の値が違う: %+v", m)
	}
}

func TestNoopMailerSendReturnsNil(t *testing.T) {
	// Act
	err := NoopMailer{}.Send(context.Background(), []string{"a1@example.com"}, "件名", "本文")

	// Assert
	if err != nil {
		t.Fatalf("NoopMailer はエラーにしないはず: %v", err)
	}
}
