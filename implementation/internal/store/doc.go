// Package store is an interface-only placeholder for persistence contracts.
//
// M0 intentionally contains no database drivers, SQL, schema, or repositories.
// M1 defines dialect-neutral repository interfaces, migration runner contracts,
// SQLite and PostgreSQL adapters, and transaction conventions after gate G-B13
// (persistence design freeze) is closed. No driver imports may appear here in M0.
package store
