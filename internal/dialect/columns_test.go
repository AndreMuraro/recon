package dialect

import (
	"errors"
	"strings"
	"testing"

	"github.com/AndreMuraro/recon/internal/canon"
)

func TestColumnsSQL(t *testing.T) {
	t.Parallel()
	for _, d := range dialects {
		for _, tt := range []struct {
			table []string
			want  []string
		}{
			{[]string{"t"}, []string{"table_schema = current_schema()"}},
			{[]string{"s", "t"}, []string{"table_schema = " + d.StringLiteral("s")}},
			{[]string{"c", "s", "t"}, []string{"table_catalog = " + d.StringLiteral("c")}},
		} {
			q, err := ColumnsSQL(d, tt.table)
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range append(tt.want, "table_name = "+d.StringLiteral("t")) {
				if !strings.Contains(q, w) {
					t.Errorf("%s %v: %q lacks %q", d.Name(), tt.table, q, w)
				}
			}
			if strings.Contains(strings.ToUpper(q), "ORDER BY") {
				t.Errorf("%s: %q has an ORDER BY", d.Name(), q)
			}
		}
		for _, bad := range [][]string{nil, {"a", "b", "c", "d"}, {""}, {"s", "t\x00"}} {
			if _, err := ColumnsSQL(d, bad); !errors.Is(err, ErrTableName) {
				t.Errorf("%s %q: got %v, want %v", d.Name(), bad, err, ErrTableName)
			}
		}
	}
}

func TestDatabricksDescribeSQL(t *testing.T) {
	t.Parallel()
	d := Databricks{}
	for _, tt := range []struct {
		table []string
		want  string
	}{
		{[]string{"orders"}, "DESCRIBE TABLE `orders`"},
		{[]string{"samples", "tpch", "orders"}, "DESCRIBE TABLE `samples`.`tpch`.`orders`"},
		{[]string{"odd`name"}, "DESCRIBE TABLE `odd``name`"},
	} {
		if got, err := d.DescribeSQL(tt.table); err != nil || got != tt.want {
			t.Errorf("DescribeSQL(%q) = %q, %v; want %q", tt.table, got, err, tt.want)
		}
	}
	for _, bad := range [][]string{nil, {"a", "b", "c", "d"}, {""}} {
		if _, err := d.DescribeSQL(bad); !errors.Is(err, ErrTableName) {
			t.Errorf("%q: got %v, want %v", bad, err, ErrTableName)
		}
	}
}

func TestDatabricksDescribedColumns(t *testing.T) {
	t.Parallel()
	d := Databricks{}
	// As Databricks returns DESCRIBE TABLE, NULL comments read as "", with the clustering
	// section that follows a liquid-clustered table's columns.
	rows := [][]string{
		{"o_orderkey", "bigint", ""},
		{"o_totalprice", "decimal(18,2)", "price"},
		{"o_shippriority", "int", ""},
		{"ts", "timestamp_ntz", ""},
		{"tags", "array<decimal(10,2)>", ""},
		{"attrs", "struct<a:int,b:string>", ""},
		{"code", "varchar(10)", ""},
		{"#hash", "string", "a column whose name starts with #"},
		{"# Clustering Information", "", ""},
		{"# col_name", "data_type", "comment"},
		{"o_orderkey", "bigint", ""},
	}
	infos, err := d.DescribedColumns(rows)
	if err != nil {
		t.Fatal(err)
	}
	want := []ColumnInfo{
		{Name: "o_orderkey", DataType: "BIGINT", Position: 1},
		{Name: "o_totalprice", DataType: "DECIMAL", Precision: 18, Scale: 2, HasScale: true, Position: 2},
		{Name: "o_shippriority", DataType: "INT", Position: 3},
		{Name: "ts", DataType: "TIMESTAMP_NTZ", Position: 4},
		{Name: "tags", DataType: "ARRAY", Position: 5},
		{Name: "attrs", DataType: "STRUCT", Position: 6},
		{Name: "code", DataType: "VARCHAR", Position: 7},
		{Name: "#hash", DataType: "STRING", Position: 8},
	}
	if len(infos) != len(want) {
		t.Fatalf("got %d columns, want %d: %+v", len(infos), len(want), infos)
	}
	for i := range want {
		if infos[i] != want[i] {
			t.Errorf("column %d: got %+v, want %+v", i+1, infos[i], want[i])
		}
	}
	// The described types map as information_schema's would.
	for i, typ := range []canon.Type{
		canon.TypeInt, canon.TypeDecimal, canon.TypeInt, canon.TypeTimestamp,
		canon.TypeInvalid, canon.TypeInvalid, canon.TypeString, canon.TypeString,
	} {
		if got, _, _ := d.ColumnType(&infos[i]); got != typ {
			t.Errorf("%s: type %v, want %v", infos[i].Name, got, typ)
		}
	}

	if got, err := d.DescribedColumns([][]string{{"n", "decimal", ""}}); err != nil ||
		got[0].Precision != 10 || got[0].Scale != 0 || !got[0].HasScale {
		t.Errorf("a bare decimal: got %+v, %v; want DECIMAL(10, 0)", got, err)
	}
	for _, bad := range [][][]string{{{"n"}}, {{"n", "decimal(x,2)", ""}}, {{"n", "decimal(10)", ""}}} {
		if _, err := d.DescribedColumns(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestStringLiteral(t *testing.T) {
	t.Parallel()
	tests := []struct {
		d    Dialect
		in   string
		want string
	}{
		{DuckDB{}, `it's a \ path`, `'it''s a \ path'`},
		{Postgres{}, `it's a \ path`, `E'it\'s a \\ path'`},
		{Postgres{}, "plain", "E'plain'"},
		{Snowflake{}, `it's a \ path`, `'it\'s a \\ path'`},
		{Databricks{}, `it's a \ path`, `'it\'s a \\ path'`},
	}
	for _, tt := range tests {
		if got := tt.d.StringLiteral(tt.in); got != tt.want {
			t.Errorf("%s.StringLiteral(%q) = %s, want %s", tt.d.Name(), tt.in, got, tt.want)
		}
	}
}

func TestColumnType(t *testing.T) {
	t.Parallel()
	type want struct {
		typ   canon.Type
		scale int32
	}
	dec := func(p, s int32) ColumnInfo { return ColumnInfo{Precision: p, Scale: s, HasScale: true} }
	tests := []struct {
		d    Dialect
		dt   string
		info ColumnInfo
		want want // TypeInvalid: unsupported
	}{
		{DuckDB{}, "BIGINT", ColumnInfo{}, want{canon.TypeInt, 0}},
		{DuckDB{}, "UINTEGER", ColumnInfo{}, want{canon.TypeInt, 0}},
		{DuckDB{}, "UBIGINT", ColumnInfo{}, want{}},
		{DuckDB{}, "HUGEINT", ColumnInfo{}, want{}},
		{DuckDB{}, "DECIMAL(18,2)", dec(18, 2), want{canon.TypeDecimal, 2}},
		{DuckDB{}, "FLOAT", ColumnInfo{}, want{canon.TypeFloat, 0}},
		{DuckDB{}, "TIMESTAMP WITH TIME ZONE", ColumnInfo{}, want{canon.TypeTimestamp, 0}},
		{DuckDB{}, "TIMESTAMP_MS", ColumnInfo{}, want{canon.TypeTimestamp, 0}},
		{DuckDB{}, "TIMESTAMP_NS", ColumnInfo{}, want{}},
		{DuckDB{}, "VARCHAR", ColumnInfo{}, want{canon.TypeString, 0}},
		{DuckDB{}, "UUID", ColumnInfo{}, want{}},
		{DuckDB{}, "INTEGER[]", ColumnInfo{}, want{}},
		{Postgres{}, "integer", ColumnInfo{}, want{canon.TypeInt, 0}},
		{Postgres{}, "numeric", dec(12, 3), want{canon.TypeDecimal, 3}},
		{Postgres{}, "numeric", ColumnInfo{}, want{}}, // no declared scale
		{Postgres{}, "numeric", dec(50, 2), want{}},   // beyond DECIMAL(38)
		{Postgres{}, "double precision", ColumnInfo{}, want{canon.TypeFloat, 0}},
		{Postgres{}, "timestamp without time zone", ColumnInfo{}, want{canon.TypeTimestamp, 0}},
		{Postgres{}, "character", ColumnInfo{}, want{canon.TypeString, 0}},
		{Postgres{}, "jsonb", ColumnInfo{}, want{}},
		{Postgres{}, "ARRAY", ColumnInfo{}, want{}},
		{Snowflake{}, "NUMBER", dec(38, 0), want{canon.TypeInt, 0}},
		{Snowflake{}, "NUMBER", dec(18, 4), want{canon.TypeDecimal, 4}},
		{Snowflake{}, "FLOAT", ColumnInfo{}, want{canon.TypeFloat, 0}},
		{Snowflake{}, "TEXT", ColumnInfo{}, want{canon.TypeString, 0}},
		{Snowflake{}, "TIMESTAMP_TZ", ColumnInfo{}, want{canon.TypeTimestamp, 0}},
		{Snowflake{}, "VARIANT", ColumnInfo{}, want{}},
		{Snowflake{}, "TIME", ColumnInfo{}, want{}},
		{Databricks{}, "INT", ColumnInfo{}, want{canon.TypeInt, 0}},
		{Databricks{}, "DECIMAL", dec(10, 2), want{canon.TypeDecimal, 2}},
		{Databricks{}, "TIMESTAMP_NTZ", ColumnInfo{}, want{canon.TypeTimestamp, 0}},
		{Databricks{}, "STRING", ColumnInfo{}, want{canon.TypeString, 0}},
		{Databricks{}, "MAP", ColumnInfo{}, want{}},
		{Databricks{}, "BINARY", ColumnInfo{}, want{}},
	}
	for _, tt := range tests {
		info := tt.info
		info.Name, info.DataType = "c", tt.dt
		typ, scale, err := tt.d.ColumnType(&info)
		if tt.want.typ == canon.TypeInvalid {
			if !errors.Is(err, ErrUnsupported) || !strings.Contains(err.Error(), tt.dt) {
				t.Errorf("%s %s: got %v, want an unsupported-type error naming the type", tt.d.Name(), tt.dt, err)
			}
			continue
		}
		if err != nil || typ != tt.want.typ || scale != tt.want.scale {
			t.Errorf("%s %s: got %v %d %v, want %v %d", tt.d.Name(), tt.dt, typ, scale, err, tt.want.typ, tt.want.scale)
		}
	}
}
