package phhistory

import "testing"

func TestReplacePlaceholders_MySQLAndPostgres(t *testing.T) {
	// MySQL '?' placeholders
	gotMySQL := ReplacePlaceholders("UPDATE `users` SET `name` = ?, `note` = ? WHERE `id` = ?", "O'Reilly", nil, 42)
	wantMySQL := "UPDATE `users` SET `name` = 'O''Reilly', `note` = NULL WHERE `id` = 42"
	if gotMySQL != wantMySQL {
		t.Errorf("MySQL ReplacePlaceholders = %q, want %q", gotMySQL, wantMySQL)
	}

	// Postgres '$1..$N' placeholders + literal '$'/'?' ignored + out-of-order / repeated refs
	gotPG := ReplacePlaceholders(`UPDATE "public"."users" SET "price_hint" = '$1 and ?', "name" = $2, "bio" = $3 WHERE "id" = $1 OR "alt_id" = $1`, 7, "Alice", nil)
	wantPG := `UPDATE "public"."users" SET "price_hint" = '$1 and ?', "name" = 'Alice', "bio" = NULL WHERE "id" = 7 OR "alt_id" = 7`
	if gotPG != wantPG {
		t.Errorf("Postgres ReplacePlaceholders = %q, want %q", gotPG, wantPG)
	}
}
