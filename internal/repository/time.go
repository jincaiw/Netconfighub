package repository

import (
	"fmt"
	"time"

	"gorm.io/gorm"
)

// SQLite stores the Go driver's original offset and variable-length fraction.
// Normalize the whole second with SQLite and pad the fraction separately:
// julianday() rounds fractions to milliseconds, including across midnight.
// column is always an internal column name or expression, never request data.
func instantColumn(db *gorm.DB, column string) string {
	if db.Dialector.Name() != "sqlite" {
		return column
	}
	return fmt.Sprintf(`(strftime('%%Y-%%m-%%d %%H:%%M:%%S',substr(%[1]s,1,19) ||
        CASE WHEN substr(%[1]s,-6,1) IN ('+','-') THEN substr(%[1]s,-6) ELSE '' END) || '.' ||
        CASE WHEN substr(%[1]s,20,1)='.' THEN
          substr(rtrim(substr(%[1]s,21,CASE WHEN substr(%[1]s,-6,1) IN ('+','-') THEN length(%[1]s)-26 ELSE 9 END),'Z') || '000000000',1,9)
        ELSE '000000000' END)`, column)
}

func instantValue(db *gorm.DB, at time.Time) any {
	if db.Dialector.Name() == "sqlite" {
		return at.UTC().Format("2006-01-02 15:04:05.000000000")
	}
	return at
}

func newestFirst(db *gorm.DB, column string) string {
	return instantColumn(db, column) + " DESC, id DESC"
}
