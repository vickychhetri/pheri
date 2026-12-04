package ui

import (
	"strings"
	"testing"
)

func TestFormatSQLQuery_SimpleAndMultiColumnSelect(t *testing.T) {
	gotSingle := FormatSQLQuery("select * from users where id = -1 limit 10;")
	wantSingle := "SELECT *\nFROM users\nWHERE id = -1\nLIMIT 10;"
	if gotSingle != wantSingle {
		t.Errorf("single select mismatch:\ngot:\n%s\nwant:\n%s", gotSingle, wantSingle)
	}

	gotMulti := FormatSQLQuery("select distinct u.id,u.name,count(*) as total from users u where u.status='active' and u.age between 18 and 65 group by u.id,u.name having count(*)>1 order by total desc limit 50;")
	wantMulti := strings.Join([]string{
		"SELECT DISTINCT",
		"  u.id,",
		"  u.name,",
		"  COUNT(*) AS total",
		"FROM users u",
		"WHERE u.status = 'active'",
		"  AND u.age BETWEEN 18 AND 65",
		"GROUP BY u.id, u.name",
		"HAVING COUNT(*) > 1",
		"ORDER BY total DESC",
		"LIMIT 50;",
	}, "\n")
	if gotMulti != wantMulti {
		t.Errorf("multi-column select mismatch:\ngot:\n%s\nwant:\n%s", gotMulti, wantMulti)
	}
}

func TestFormatSQLQuery_JoinsAndBoolGroups(t *testing.T) {
	raw := "select u.id,o.total from users u inner join orders o on u.id=o.user_id and o.status='paid' left outer join refunds r on r.order_id=o.id where (u.role='admin' or u.role='owner') and u.deleted_at is null;"
	got := FormatSQLQuery(raw)
	want := strings.Join([]string{
		"SELECT",
		"  u.id,",
		"  o.total",
		"FROM users u",
		"INNER JOIN orders o",
		"  ON u.id = o.user_id",
		"  AND o.status = 'paid'",
		"LEFT OUTER JOIN refunds r",
		"  ON r.order_id = o.id",
		"WHERE (",
		"    u.role = 'admin'",
		"    OR u.role = 'owner'",
		"  )",
		"  AND u.deleted_at IS NULL;",
	}, "\n")
	if got != want {
		t.Errorf("joins mismatch:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestFormatSQLQuery_CTEsAndNestedSubqueries(t *testing.T) {
	raw := "with active_users as (select id,name from users where active=1), recent_orders as (select user_id,count(*) as cnt from orders where total>100 group by user_id) select u.id,u.name,(select max(p.amount) from payments p where p.user_id=u.id) as max_pay from active_users u left join recent_orders o on u.id=o.user_id where u.id in (select user_id from vip_members where tier in ('gold','platinum'));"
	got := FormatSQLQuery(raw)
	want := strings.Join([]string{
		"WITH",
		"  active_users AS (",
		"    SELECT",
		"      id,",
		"      name",
		"    FROM users",
		"    WHERE active = 1",
		"  ),",
		"  recent_orders AS (",
		"    SELECT",
		"      user_id,",
		"      COUNT(*) AS cnt",
		"    FROM orders",
		"    WHERE total > 100",
		"    GROUP BY user_id",
		"  )",
		"SELECT",
		"  u.id,",
		"  u.name,",
		"  (",
		"    SELECT MAX(p.amount)",
		"    FROM payments p",
		"    WHERE p.user_id = u.id",
		"  ) AS max_pay",
		"FROM active_users u",
		"LEFT JOIN recent_orders o",
		"  ON u.id = o.user_id",
		"WHERE u.id IN (",
		"  SELECT user_id",
		"  FROM vip_members",
		"  WHERE tier IN ('gold', 'platinum')",
		");",
	}, "\n")
	if got != want {
		t.Errorf("CTE/subquery mismatch:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestFormatSQLQuery_CaseAndWindowAndExtract(t *testing.T) {
	raw := "select id, case when score>=90 then 'A' when score>=80 then 'B' else 'C' end as grade, extract(year from created_at) as yr from students;"
	got := FormatSQLQuery(raw)
	want := strings.Join([]string{
		"SELECT",
		"  id,",
		"  CASE",
		"    WHEN score >= 90 THEN 'A'",
		"    WHEN score >= 80 THEN 'B'",
		"    ELSE 'C'",
		"  END AS grade,",
		"  extract(year FROM created_at) AS yr",
		"FROM students;",
	}, "\n")
	if got != want {
		t.Errorf("case/extract mismatch:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestFormatSQLQuery_DML_DDL_AndMultiStatement(t *testing.T) {
	raw := "insert into users (id,name) values (1,'Alice'),(2,'Bob') on duplicate key update name=values(name); update users set active=1, updated_at=now() where id=1; delete from sessions where expired=1; create table logs (id int primary key, msg varchar(255) not null);"
	got := FormatSQLQuery(raw)
	want := strings.Join([]string{
		"INSERT INTO users (id, name)",
		"VALUES",
		"  (1, 'Alice'),",
		"  (2, 'Bob')",
		"ON DUPLICATE KEY UPDATE",
		"  name = VALUES(name);",
		"",
		"UPDATE users",
		"SET",
		"  active = 1,",
		"  updated_at = NOW()",
		"WHERE id = 1;",
		"",
		"DELETE FROM sessions",
		"WHERE expired = 1;",
		"",
		"CREATE TABLE logs (",
		"  id INT PRIMARY KEY,",
		"  msg VARCHAR(255) NOT NULL",
		");",
	}, "\n")
	if got != want {
		t.Errorf("DML/DDL mismatch:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestFormatSQLQuery_PreservesLiteralsIdentifiersCommentsAndIdempotence(t *testing.T) {
	raw := "-- keep select from where lowercase\nselect u.date, u.order, `select`, 'select from where' as lit, 'O''Reilly' as esc /* block select */ from my_table u where u.key = 'and or' # hash comment\nlimit 5;"
	got := FormatSQLQuery(raw)

	for _, mustKeep := range []string{
		"-- keep select from where lowercase\n",
		"u.date",
		"u.order",
		"`select`",
		"'select from where'",
		"'O''Reilly'",
		"/* block select */",
		"u.key = 'and or'",
		"# hash comment\nLIMIT 5;",
	} {
		if !strings.Contains(got, mustKeep) {
			t.Errorf("expected formatted SQL to preserve %q, got:\n%s", mustKeep, got)
		}
	}

	// Idempotence: formatting an already-formatted script returns identical text
	secondPass := FormatSQLQuery(got)
	if secondPass != got {
		t.Errorf("formatter is not idempotent:\nfirst:\n%s\nsecond:\n%s", got, secondPass)
	}
}

func TestFormatSQLQuery_PostgresCastsOperatorsAndDollarQuotes(t *testing.T) {
	raw := `select id::text, payload::jsonb, $tag$select from where;$tag$ as body from events where tags @> '["pg"]'::jsonb and owner_id = $1;`
	got := FormatSQLQuery(raw)
	for _, wantSub := range []string{
		"id::text",
		"payload::jsonb",
		"$tag$select from where;$tag$",
		`tags @> '["pg"]'::jsonb`,
		"owner_id = $1",
	} {
		if !strings.Contains(got, wantSub) {
			t.Errorf("expected formatted SQL to contain %q, got:\n%s", wantSub, got)
		}
	}
	if second := formatSQLScript(got); second != got {
		t.Errorf("Postgres format not idempotent:\nfirst:\n%s\nsecond:\n%s", got, second)
	}
	if len(tokenizeSQL("SELECT id::int FROM t;")) == 0 {
		t.Errorf("expected non-empty token slice from tokenizeSQL")
	}
}

