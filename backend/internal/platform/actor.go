package platform

// Actor は操作する人。業務パッケージはこの人のロールと所属テナントで操作の可否を決める。
// user パッケージに依存しないよう、ここに共通の形を置く。
type Actor struct {
	UserID   string
	TenantID string
	Email    string
	Role     string
}

// ロールの名前。user.Role と同じ値を使う。
const (
	RoleAdmin     = "admin"
	RoleSales     = "sales"
	RoleWarehouse = "warehouse"
)

// HasRole は、Actor のロールが指定したロールのどれかかを返す。
func (a Actor) HasRole(roles ...string) bool {
	for _, r := range roles {
		if a.Role == r {
			return true
		}
	}
	return false
}
