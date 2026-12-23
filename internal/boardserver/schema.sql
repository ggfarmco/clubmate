CREATE TABLE boards(
	id TEXT PRIMARY KEY,
	state TEXT NOT NULL,
	state_at INTEGER NOT NULL,
	restored INTEGER NOT NULL DEFAULT 0,
	owner TEXT NOT NULL,
	engine_no INTEGER NOT NULL,
	engine_device TEXT NOT NULL,
	rev_n INTEGER NOT NULL DEFAULT 0,
	rev_id TEXT NOT NULL DEFAULT '',
	seq INTEGER NOT NULL DEFAULT 0,
	seq_floor INTEGER NOT NULL DEFAULT 0,
	people_no INTEGER NOT NULL DEFAULT 0,
	seen_at INTEGER NOT NULL DEFAULT 0
) STRICT;
CREATE TABLE records(
	board TEXT NOT NULL,
	key TEXT NOT NULL,
	kind TEXT NOT NULL,
	card TEXT NOT NULL,
	hash TEXT NOT NULL,
	to_person TEXT NOT NULL,
	open INTEGER NOT NULL,
	body BLOB,
	seq INTEGER NOT NULL,
	deleted INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY(board, key)
) STRICT;
CREATE INDEX records_seq ON records(board, seq);
CREATE TABLE blobs(
	board TEXT NOT NULL,
	sha256 TEXT NOT NULL,
	size INTEGER NOT NULL,
	put_at INTEGER NOT NULL,
	PRIMARY KEY(board, sha256)
) STRICT;
CREATE TABLE record_blobs(
	board TEXT NOT NULL,
	key TEXT NOT NULL,
	sha256 TEXT NOT NULL,
	n INTEGER NOT NULL,
	PRIMARY KEY(board, key, sha256)
) STRICT;
CREATE INDEX record_blobs_file ON record_blobs(board, sha256);
CREATE TABLE people(
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	host INTEGER NOT NULL DEFAULT 0
) STRICT;
CREATE TABLE members(
	board TEXT NOT NULL,
	person TEXT NOT NULL,
	level TEXT NOT NULL,
	state TEXT NOT NULL,
	colour TEXT NOT NULL DEFAULT '',
	since INTEGER NOT NULL,
	PRIMARY KEY(board, person)
) STRICT;
CREATE INDEX members_person ON members(person);
CREATE TABLE devices(
	id TEXT PRIMARY KEY,
	person TEXT NOT NULL,
	token_hash TEXT NOT NULL UNIQUE,
	public_key BLOB NOT NULL,
	kind TEXT NOT NULL,
	name TEXT NOT NULL,
	created INTEGER NOT NULL
) STRICT;
CREATE INDEX devices_person ON devices(person);
CREATE TABLE invites(
	id TEXT PRIMARY KEY,
	board TEXT NOT NULL,
	code_hash TEXT NOT NULL UNIQUE,
	level TEXT NOT NULL,
	created INTEGER NOT NULL,
	expires INTEGER NOT NULL,
	used_at INTEGER NOT NULL DEFAULT 0,
	cancelled_at INTEGER NOT NULL DEFAULT 0
) STRICT;
CREATE INDEX invites_board ON invites(board);
CREATE TABLE joins(
	id TEXT PRIMARY KEY,
	board TEXT NOT NULL,
	person TEXT NOT NULL,
	device TEXT NOT NULL,
	level TEXT NOT NULL,
	created INTEGER NOT NULL,
	state TEXT NOT NULL
) STRICT;
CREATE INDEX joins_board ON joins(board);
CREATE TABLE tries(
	address TEXT NOT NULL,
	hour INTEGER NOT NULL,
	n INTEGER NOT NULL,
	PRIMARY KEY(address, hour)
) STRICT;
