//go:build integration

package integration

import (
	"testing"

	"github.com/everfid-ever/pnl-engine/tests/testutil"
)

func TestM1APIContractsMySQL(t *testing.T) {
	testutil.RunM1APIContracts(t, "../../testdata/contract/m1", httpToken, "MySQL+TCP", func(t *testing.T) testutil.M1Fixture {
		d := newDatabase(t, true)
		h, err := newHTTPAPI(app(t, d.s))
		must(t, err)
		return testutil.M1Fixture{Handler: h, MakeUnavailable: func() error {
			_, err := d.db.ExecContext(ctx, "UPDATE schema_migrations SET dirty=TRUE WHERE version=1")
			return err
		}, MakeWriteFail: func() error {
			_, err := d.db.ExecContext(ctx, "CREATE TRIGGER contract_fail_version BEFORE UPDATE ON accounts FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='SECRET_CONTRACT_STORAGE_FAILURE'")
			return err
		}}
	})
}
