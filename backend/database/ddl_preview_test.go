package database

import (
	"strings"
	"testing"
)

// rewriteDDL with an empty qualifier never touches the Provider, so a nil
// provider is safe in these tests. The trailing ";\n" is stripped so the
// assertions stay on the statement body.
func rewrite(t *testing.T, dump string, opts DDLGenOptions) string {
	t.Helper()
	return strings.TrimRight(rewriteDDL(nil, dump, "v", "", opts), "\n")
}

func TestRewriteDDLOrReplaceMySQLViewWithDefiner(t *testing.T) {
	dump := "CREATE ALGORITHM=UNDEFINED DEFINER=`xcreator`@`%` SQL SECURITY DEFINER VIEW `v_fpj_page` AS select 1;\n"
	out := rewrite(t, dump, DDLGenOptions{OrReplace: true})
	want := "CREATE OR REPLACE ALGORITHM=UNDEFINED DEFINER=`xcreator`@`%` SQL SECURITY DEFINER VIEW `v_fpj_page` AS select 1;"
	if out != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}
}

func TestRewriteDDLOrReplaceIdempotentWhenDumpAlreadyHasIt(t *testing.T) {
	dump := "CREATE OR REPLACE VIEW v AS select 1;\n"
	out := rewrite(t, dump, DDLGenOptions{OrReplace: true})
	if out != "CREATE OR REPLACE VIEW v AS select 1;" {
		t.Fatalf("duplicated OR REPLACE: %s", out)
	}
}

func TestRewriteDDLOrReplaceBareView(t *testing.T) {
	out := rewrite(t, "CREATE VIEW v AS select 1;\n", DDLGenOptions{OrReplace: true})
	if out != "CREATE OR REPLACE VIEW v AS select 1;" {
		t.Fatalf("got: %s", out)
	}
}

func TestRewriteDDLOrReplaceLeavesTableAlone(t *testing.T) {
	dump := "CREATE TABLE `t` (`id` int NOT NULL);\n"
	out := rewrite(t, dump, DDLGenOptions{OrReplace: true})
	if out != "CREATE TABLE `t` (`id` int NOT NULL);" {
		t.Fatalf("table touched by OR REPLACE: %s", out)
	}
}

func TestRewriteDDLIfNotExistsTable(t *testing.T) {
	out := rewrite(t, "CREATE TABLE `t` (`id` int NOT NULL);\n", DDLGenOptions{IfNotExists: true})
	if out != "CREATE TABLE IF NOT EXISTS `t` (`id` int NOT NULL);" {
		t.Fatalf("got: %s", out)
	}
}

func TestRewriteDDLStripsDropAndComments(t *testing.T) {
	dump := "-- Table structure for t\nDROP TABLE IF EXISTS `t`;\nCREATE TABLE `t` (`id` int NOT NULL);\n"
	out := rewrite(t, dump, DDLGenOptions{})
	if out != "CREATE TABLE `t` (`id` int NOT NULL);" {
		t.Fatalf("got: %s", out)
	}
}
