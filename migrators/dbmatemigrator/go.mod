module github.com/peterldowns/pgtestdb/migrators/dbmatemigrator

go 1.26.0

replace github.com/peterldowns/pgtestdb => ../../

require (
	github.com/amacneil/dbmate/v2 v2.39.0
	github.com/jackc/pgx/v5 v5.14.0
	github.com/peterldowns/pgtestdb v0.1.1
	github.com/peterldowns/testy v0.0.8
)

require (
	github.com/go-sql-driver/mysql v1.10.1 // indirect
	github.com/google/go-cmp v0.7.0 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.4 // indirect
	github.com/lib/pq v1.12.3 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/text v0.44.0 // indirect
)
