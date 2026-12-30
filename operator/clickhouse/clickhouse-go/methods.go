package clickhouse_go

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"math"
	"reflect"
	"strings"

	clickhouse "github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	"github.com/leisurelicht/norm/internal/config"
	"github.com/leisurelicht/norm/internal/logger"
	"github.com/leisurelicht/norm/internal/operator"
	ck "github.com/leisurelicht/norm/internal/operator/clickhouse"
)

func Open(opt *clickhouse.Options) (driver.Conn, error) {
	if config.IsDebug() {
		log.SetFlags(log.LstdFlags | log.Lshortfile)
	}

	return clickhouse.Open(opt)
}

const dbTag = "ch"

type OperatorImpl struct {
	conn driver.Conn
	operator.AddOptions
}

func NewOperator(conn driver.Conn, opts ...operator.AddFunc) OperatorImpl {
	addOptions := operator.DefaultAddOptions(dbTag)
	for _, opt := range opts {
		opt(&addOptions)
	}
	return OperatorImpl{
		conn:       conn,
		AddOptions: addOptions,
	}
}

func (d OperatorImpl) SetTableName(tableName string) operator.Operator {
	if d.TableName == "" {
		d.TableName = tableName
	}
	return d
}

func (d OperatorImpl) WithSession(session any) operator.Operator {
	return d
}

func (d OperatorImpl) GetTableName() string {
	return d.TableName
}

func (d OperatorImpl) GetPlaceholder() string {
	return d.Placeholder
}

func (d OperatorImpl) GetDBTag() string {
	return d.DBTag
}

func (d OperatorImpl) OperatorSQL(operator, method string) string {
	op, ok := ck.Operators[operator]
	if !ok {
		return ""
	}
	if method == "" {
		return op
	}
	if methodSQL, ok := ck.Methods[method]; ok {
		op = strings.ReplaceAll(op, "?", methodSQL)
	}
	return op
}

func (d OperatorImpl) Insert(ctx context.Context, query string, args ...any) (id int64, err error) {
	err = d.conn.AsyncInsert(ctx, query, true, args...)
	if err != nil {
		return 0, err
	}

	return 0, nil
}

func (d OperatorImpl) BulkInsert(ctx context.Context, query string, args []string, data []map[string]any) (num int64, err error) {
	batch, err := d.conn.PrepareBatch(ctx, query)
	if err != nil {
		return 0, err
	}
	defer batch.Close()

	values := make([]any, len(args))
	for _, row := range data {
		for i, arg := range args {
			if val, ok := row[arg]; ok {
				values[i] = val
			}
		}

		if err := batch.Append(values...); err != nil {
			logger.Errorf("BulkInsert append error: %s", err)
			return 0, err
		}
		num++
	}
	if err := batch.Send(); err != nil {
		logger.Errorf("BulkInsert send error: %s", err)
		return 0, err
	}

	batch.Columns()
	return num, nil
}

func (d OperatorImpl) Remove(ctx context.Context, query string, args ...any) (num int64, err error) {
	return 0, fmt.Errorf("remove not implemented for clickhouse")
}

func (d OperatorImpl) Update(ctx context.Context, query string, args ...any) (num int64, err error) {
	return 0, fmt.Errorf("update not implemented for clickhouse")
}

func (d OperatorImpl) countRows(ctx context.Context, condition string, args ...any) (uint64, error) {
	query := "SELECT count() FROM " + d.TableName + condition
	// The native driver requires the scan destination to match ClickHouse UInt64.
	var count uint64
	err := d.conn.QueryRow(ctx, query, args...).Scan(&count)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		logger.Errorf("Count error: %s", err)
		return 0, err
	}
	return count, nil
}

func (d OperatorImpl) Count(ctx context.Context, condition string, args ...any) (int64, error) {
	count, err := d.countRows(ctx, condition, args...)
	if err != nil {
		return 0, err
	}
	if count > math.MaxInt64 {
		return 0, fmt.Errorf("clickhouse count %d exceeds int64", count)
	}
	return int64(count), nil
}

func (d OperatorImpl) Exist(ctx context.Context, condition string, args ...any) (bool, error) {
	count, err := d.countRows(ctx, condition, args...)
	return count > 0, err
}

func (d OperatorImpl) FindOne(ctx context.Context, model any, query string, args ...any) (err error) {
	err = d.conn.QueryRow(ctx, query, args...).ScanStruct(model)

	switch {
	case err == nil:
		return nil
	case errors.Is(err, sql.ErrNoRows):
		return operator.ErrNotFound
	default:
		logger.Errorf("FindOne error: %s", err)
		return err
	}

}

func (d OperatorImpl) FindAll(ctx context.Context, model any, query string, args ...any) (err error) {
	rows, err := d.conn.Query(ctx, query, args...)
	if err != nil {
		return err
	}

	defer func() { _ = rows.Close() }()

	rv := reflect.ValueOf(model)
	sliceValue := rv.Elem()
	elementType := sliceValue.Type().Elem()

	for rows.Next() {
		newElement := reflect.New(elementType).Interface()

		if err := rows.ScanStruct(newElement); err != nil {
			logger.Errorf("FindAll scan struct failed. error: %s", err)
			return err
		}
		sliceValue.Set(reflect.Append(sliceValue, reflect.ValueOf(newElement).Elem()))
	}

	return nil
}
