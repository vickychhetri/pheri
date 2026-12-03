// ui/editor_suggest.go
package ui

import (
	"github.com/rivo/tview"
	"mysql-tui/util"
	"strings"
)

var sqlTemplates = []string{
	// --- DATABASE CREATION ---
	"CREATE DATABASE company_db",
	"DROP DATABASE old_company_db",

	// --- TABLE CREATION & MODIFICATION ---
	"CREATE TABLE employees (id INT PRIMARY KEY AUTO_INCREMENT, name VARCHAR(100), age INT, department_id INT, hire_date DATE)",
	"ALTER TABLE employees ADD COLUMN salary DECIMAL(10,2)",
	"ALTER TABLE employees DROP COLUMN middle_name",
	"ALTER TABLE employees RENAME TO staff",
	"ALTER TABLE employees MODIFY age SMALLINT",
	"ALTER TABLE employees ADD CONSTRAINT fk_department FOREIGN KEY (department_id) REFERENCES departments(id)",
	"DROP TABLE employees",
	"TRUNCATE TABLE logs",

	// --- INDEXES ---
	"CREATE INDEX idx_emp_name ON employees (name)",
	"CREATE UNIQUE INDEX idx_users_email ON users (email)",
	"DROP INDEX idx_emp_name ON employees",

	// --- INSERT DATA ---
	"INSERT INTO employees (name, age, department_id) VALUES ('John Doe', 30, 2)",
	"INSERT INTO departments (id, name) VALUES (1, 'HR'), (2, 'Engineering')",
	"INSERT INTO archive_employees (id, name) SELECT id, name FROM employees WHERE status = 'inactive'",

	// --- DELETE & UPDATE DATA ---
	"DELETE FROM employees WHERE department_id = 5",
	"DELETE FROM employees",
	"UPDATE employees SET salary = salary + 1000 WHERE performance = 'excellent'",

	// --- SIMPLE SELECT ---
	"SELECT * FROM employees",
	"SELECT name, age FROM employees WHERE department_id = 2",
	"SELECT name FROM employees ORDER BY hire_date DESC",
	"SELECT DISTINCT job_title FROM employees",
	"SELECT * FROM employees LIMIT 10 OFFSET 5",

	// --- SELECT WITH CONDITIONS ---
	"WHERE age > 25",
	"WHERE name LIKE 'J%'",
	"WHERE salary BETWEEN 30000 AND 50000",
	"WHERE department_id IN (1, 2, 3)",
	"WHERE hire_date IS NOT NULL",

	// --- AGGREGATES & GROUPING ---
	"SELECT COUNT(*) FROM employees",
	"SELECT AVG(salary) FROM employees WHERE department_id = 2",
	"SELECT department_id, SUM(salary) FROM employees GROUP BY department_id",
	"SELECT department_id, COUNT(*) FROM employees GROUP BY department_id",
	"SELECT department_id, AVG(salary) FROM employees GROUP BY department_id HAVING AVG(salary) > 50000",

	// --- JOIN OPERATIONS ---
	"SELECT e.name, d.name FROM employees e INNER JOIN departments d ON e.department_id = d.id",
	"SELECT e.name, d.name FROM employees e LEFT JOIN departments d ON e.department_id = d.id",
	"SELECT e.name, d.name FROM employees e RIGHT JOIN departments d ON e.department_id = d.id",
	"SELECT e.name, d.name FROM employees e FULL OUTER JOIN departments d ON e.department_id = d.id", // (if supported)

	// --- SUBQUERIES ---
	"SELECT name FROM employees WHERE department_id = (SELECT id FROM departments WHERE name = 'Engineering')",
	"SELECT name FROM employees WHERE salary > (SELECT AVG(salary) FROM employees)",

	// --- ORDER / LIMIT / OFFSET ---
	"ORDER BY hire_date DESC",
	"LIMIT 10",
	"OFFSET 20",

	// --- VIEWS ---
	"CREATE VIEW active_employees AS SELECT id, name FROM employees WHERE status = 'active'",

	// --- TRANSACTIONS ---
	"START TRANSACTION",
	"COMMIT",
	"ROLLBACK",

	// --- USER & PERMISSIONS (MySQL Specific) ---
	"CREATE USER 'user1'@'localhost' IDENTIFIED BY 'password123'",
	"GRANT SELECT, INSERT ON company_db.* TO 'user1'@'localhost'",
	"REVOKE INSERT ON company_db.* FROM 'user1'@'localhost'",
	"DROP USER 'user1'@'localhost'",

	// --- STORED PROCEDURE TEMPLATE ---
	`DELIMITER //
	CREATE PROCEDURE GetEmployeeByID(IN emp_id INT)
	BEGIN
		SELECT * FROM employees WHERE id = emp_id;
	END //
	DELIMITER ;`,

	// --- TRIGGER TEMPLATE ---
	`CREATE TRIGGER before_insert_employee
	BEFORE INSERT ON employees
	FOR EACH ROW
	SET NEW.hire_date = NOW();`,
}

var sqlKeywords = []string{
	// DML (Data Manipulation Language)
	"SELECT", "INSERT", "UPDATE", "DELETE", "MERGE", "CALL", "EXPLAIN", "LOCK",

	// DDL (Data Definition Language)
	"CREATE", "ALTER", "DROP", "TRUNCATE", "RENAME", "COMMENT",

	// DCL (Data Control Language)
	"GRANT", "REVOKE",

	// TCL (Transaction Control Language)
	"COMMIT", "ROLLBACK", "SAVEPOINT", "SET TRANSACTION",

	// Clauses and Operators
	"FROM", "WHERE", "HAVING", "GROUP BY", "ORDER BY", "LIMIT", "OFFSET",
	"VALUES", "INTO", "DISTINCT", "UNION", "UNION ALL", "INTERSECT", "EXCEPT",

	// Joins
	"JOIN", "INNER JOIN", "LEFT JOIN", "RIGHT JOIN", "FULL JOIN", "CROSS JOIN", "NATURAL JOIN", "ON", "USING",

	// Conditions
	"AND", "OR", "NOT", "IN", "LIKE", "IS NULL", "IS NOT NULL", "BETWEEN", "EXISTS",

	// Data Types (for completeness)
	"INT", "INTEGER", "VARCHAR", "CHAR", "TEXT", "DATE", "DATETIME", "BOOLEAN", "DECIMAL", "FLOAT",

	// Miscellaneous
	"AS", "DESC", "ASC", "CASE", "WHEN", "THEN", "ELSE", "END", "DEFAULT", "PRIMARY KEY", "FOREIGN KEY",
	"AUTO_INCREMENT", "INDEX", "CONSTRAINT", "REFERENCES", "CHECK", "IF", "ALL", "ANY", "SOME",

	// Functions (optional)
	"COUNT", "SUM", "AVG", "MIN", "MAX", "NOW", "COALESCE", "NULLIF", "ROUND", "LENGTH",
}

func getSQLSuggestions(prefix string) []string {

	util.SaveLog("prefix: " + prefix)
	prefix = strings.ToUpper(prefix)
	var suggestions []string
	for _, word := range sqlKeywords {
		if strings.HasPrefix(word, prefix) {
			suggestions = append(suggestions, word)
		}
	}
	return suggestions
}

func showSuggestionBox(app *tview.Application, mainFlex *tview.Flex, editor *tview.TextArea, suggestions []string, onSelect func(string)) {
	list := tview.NewList()
	for _, s := range suggestions {
		sugg := s // capture loop variable
		list.AddItem(s, "", 0, func() {
			onSelect(sugg)
			layout := CreateLayoutWithFooter(app, mainFlex)
			app.SetRoot(layout, true)
			app.SetFocus(editor)
		})
	}

	modal := tview.NewFlex().AddItem(list, 30, 1, true)
	app.SetRoot(modal, true).SetFocus(list)
}
