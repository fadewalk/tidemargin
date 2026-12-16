package api

import "testing"

func TestParseCSVTextSniffsDelimiterAndSkipsBlankLines(t *testing.T) {
	tab := "id\tname\ttotal\n1\tvm-a\t8\n\n2\tvm-b\t16\n"
	parsed, err := parseCSVText(tab)
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed.Columns) != 3 || parsed.Columns[1] != "name" || parsed.rowCount != 2 {
		t.Fatalf("tab csv parsed = %+v", parsed)
	}
	semi := "id;name;total\n1;vm-a;4\n"
	parsed, err = parseCSVText(semi)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.header["name"] != 1 || parsed.rows[0][2] != "4" {
		t.Fatalf("semicolon csv parsed = %+v", parsed)
	}
}

func TestParseCSVNumber(t *testing.T) {
	cases := []struct {
		in      string
		want    float64
		wantErr bool
	}{
		{"", 0, false},
		{" 12 ", 12, false},
		{"1,024", 1024, false},
		{"1_000", 1000, false},
		{"-1", 0, true},
		{"abc", 0, true},
		{"NaN", 0, true},
	}
	for _, tc := range cases {
		got, err := parseCSVNumber(tc.in)
		if (err != nil) != tc.wantErr || got != tc.want {
			t.Fatalf("parseCSVNumber(%q) = %v, %v", tc.in, got, err)
		}
	}
}

func TestCSVSourceIdentityIsStableAndDistinct(t *testing.T) {
	a, nameA := csvSourceIdentity(csvRequest{Filename: "hosts.csv"})
	b, _ := csvSourceIdentity(csvRequest{Source: "CSV Hosts"})
	if a != "csv-hosts" || b != "csv-hosts" || nameA != "hosts" {
		t.Fatalf("identity = %q / %q / %q", a, b, nameA)
	}
	zh1, _ := csvSourceIdentity(csvRequest{Source: "资产导出"})
	zh2, _ := csvSourceIdentity(csvRequest{Source: "机房台账"})
	if zh1 == zh2 || zh1 == "csv-import" {
		t.Fatalf("non-ascii sources must stay distinct: %q vs %q", zh1, zh2)
	}
}
