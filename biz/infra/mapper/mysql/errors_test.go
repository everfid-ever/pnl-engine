package mysql

import (
	"context"
	"database/sql/driver"
	"errors"
	"testing"

	"github.com/go-sql-driver/mysql"

	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

func TestTransientStorageErrorsRemainClassifiable(t *testing.T) {
	for _, original := range []error{driver.ErrBadConn, &mysql.MySQLError{Number: 1205}, &mysql.MySQLError{Number: 1213}, &mysql.MySQLError{Number: 1290}} {
		err := storageError(original)
		if !errors.Is(err, portfolio.ErrUnavailable) || !errors.Is(err, original) {
			t.Fatal(err)
		}
	}
	for _, err := range []error{nil, context.Canceled, context.DeadlineExceeded, portfolio.ErrNotFound, &mysql.MySQLError{Number: 1064}} {
		if storageError(err) != err {
			t.Fatal("changed cancellation/business/nontransient error", err)
		}
	}
}
