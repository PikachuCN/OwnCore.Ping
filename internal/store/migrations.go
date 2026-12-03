package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type migration struct {
	version int
	sql     string
}

var schemaMigrations = []migration{
	{
		version: 1,
		sql: `
CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value_json TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS admin_users (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	username TEXT NOT NULL UNIQUE,
	password_hash TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS monitor_nodes (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	role TEXT NOT NULL,
	token_hash TEXT NOT NULL DEFAULT '',
	region_code TEXT NOT NULL DEFAULT '',
	region_name TEXT NOT NULL DEFAULT '',
	latitude REAL NOT NULL DEFAULT 0,
	longitude REAL NOT NULL DEFAULT 0,
	public_ip TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'offline',
	version TEXT NOT NULL DEFAULT '',
	capabilities_json TEXT NOT NULL DEFAULT '{}',
	host_meta_json TEXT NOT NULL DEFAULT '',
	last_seen_unix INTEGER NOT NULL DEFAULT 0,
	last_seen_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_monitor_nodes_role ON monitor_nodes(role);
CREATE INDEX IF NOT EXISTS idx_monitor_nodes_status ON monitor_nodes(status);

CREATE TABLE IF NOT EXISTS servers (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	group_name TEXT NOT NULL DEFAULT '',
	host TEXT NOT NULL,
	tcp_port INTEGER NOT NULL DEFAULT 443,
	http_url TEXT NOT NULL DEFAULT '',
	enable_tcp INTEGER NOT NULL DEFAULT 1,
	enable_icmp INTEGER NOT NULL DEFAULT 1,
	enable_trace INTEGER NOT NULL DEFAULT 1,
	enable_http INTEGER NOT NULL DEFAULT 0,
	probe_node_ids_json TEXT NOT NULL DEFAULT '[]',
	bound_agent_id TEXT DEFAULT NULL REFERENCES monitor_nodes(id) ON DELETE SET NULL,
	enabled INTEGER NOT NULL DEFAULT 1,
	sort_order INTEGER NOT NULL DEFAULT 0,
	tags_json TEXT NOT NULL DEFAULT '[]',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_servers_sort ON servers(sort_order, created_at);
CREATE INDEX IF NOT EXISTS idx_servers_bound_agent ON servers(bound_agent_id);

CREATE TABLE IF NOT EXISTS ingested_batches (
	batch_id TEXT PRIMARY KEY,
	probe_node_id TEXT NOT NULL,
	ingested_unix INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_ingested_batches_ts ON ingested_batches(ingested_unix);

CREATE TABLE IF NOT EXISTS probe_samples (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	server_id TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
	probe_node_id TEXT NOT NULL REFERENCES monitor_nodes(id) ON DELETE CASCADE,
	ts_unix INTEGER NOT NULL,
	resolved_ip TEXT NOT NULL DEFAULT '',
	dns_ms REAL NOT NULL DEFAULT 0,
	tcp_min_ms REAL NOT NULL DEFAULT 0,
	tcp_avg_ms REAL NOT NULL DEFAULT 0,
	tcp_max_ms REAL NOT NULL DEFAULT 0,
	tcp_jitter_ms REAL NOT NULL DEFAULT 0,
	tcp_fail_pct REAL NOT NULL DEFAULT 0,
	icmp_min_ms REAL NOT NULL DEFAULT 0,
	icmp_avg_ms REAL NOT NULL DEFAULT 0,
	icmp_max_ms REAL NOT NULL DEFAULT 0,
	icmp_jitter_ms REAL NOT NULL DEFAULT 0,
	icmp_loss_pct REAL NOT NULL DEFAULT 0,
	http_status INTEGER NOT NULL DEFAULT 0,
	http_ms REAL NOT NULL DEFAULT 0,
	effective_ms REAL NOT NULL DEFAULT 0,
	effective_jitter_ms REAL NOT NULL DEFAULT 0,
	effective_loss_pct REAL NOT NULL DEFAULT 0,
	reachable INTEGER NOT NULL DEFAULT 0,
	error_msg TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_probe_samples_server_probe_ts ON probe_samples(server_id, probe_node_id, ts_unix DESC);
CREATE INDEX IF NOT EXISTS idx_probe_samples_probe_ts ON probe_samples(probe_node_id, ts_unix DESC);
CREATE INDEX IF NOT EXISTS idx_probe_samples_ts ON probe_samples(ts_unix);

CREATE TABLE IF NOT EXISTS probe_rollup_5m (
	server_id TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
	probe_node_id TEXT NOT NULL REFERENCES monitor_nodes(id) ON DELETE CASCADE,
	bucket_unix INTEGER NOT NULL,
	sample_count INTEGER NOT NULL,
	ok_count INTEGER NOT NULL,
	avg_ms REAL NOT NULL,
	p95_ms REAL NOT NULL,
	max_ms REAL NOT NULL,
	avg_jitter_ms REAL NOT NULL,
	avg_loss_pct REAL NOT NULL,
	PRIMARY KEY (server_id, probe_node_id, bucket_unix)
);

CREATE INDEX IF NOT EXISTS idx_probe_rollup_5m_bucket ON probe_rollup_5m(bucket_unix);

CREATE TABLE IF NOT EXISTS probe_rollup_1h (
	server_id TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
	probe_node_id TEXT NOT NULL REFERENCES monitor_nodes(id) ON DELETE CASCADE,
	bucket_unix INTEGER NOT NULL,
	sample_count INTEGER NOT NULL,
	ok_count INTEGER NOT NULL,
	avg_ms REAL NOT NULL,
	p95_ms REAL NOT NULL,
	max_ms REAL NOT NULL,
	avg_jitter_ms REAL NOT NULL,
	avg_loss_pct REAL NOT NULL,
	PRIMARY KEY (server_id, probe_node_id, bucket_unix)
);

CREATE INDEX IF NOT EXISTS idx_probe_rollup_1h_bucket ON probe_rollup_1h(bucket_unix);

CREATE TABLE IF NOT EXISTS traceroute_snapshots (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	server_id TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
	probe_node_id TEXT NOT NULL REFERENCES monitor_nodes(id) ON DELETE CASCADE,
	ts_unix INTEGER NOT NULL,
	resolved_ip TEXT NOT NULL DEFAULT '',
	entry_country TEXT NOT NULL DEFAULT '',
	entry_country_name TEXT NOT NULL DEFAULT '',
	entry_asn INTEGER NOT NULL DEFAULT 0,
	entry_org TEXT NOT NULL DEFAULT '',
	hop_count INTEGER NOT NULL DEFAULT 0,
	hops_json TEXT NOT NULL DEFAULT '[]',
	country_path_json TEXT NOT NULL DEFAULT '[]',
	carrier_tags_json TEXT NOT NULL DEFAULT '[]',
	primary_carrier TEXT NOT NULL DEFAULT '',
	is_detour INTEGER NOT NULL DEFAULT 0,
	detour_reason TEXT NOT NULL DEFAULT '',
	path_signature TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_trace_server_probe_ts ON traceroute_snapshots(server_id, probe_node_id, ts_unix DESC);
CREATE INDEX IF NOT EXISTS idx_trace_ts ON traceroute_snapshots(ts_unix);

CREATE TABLE IF NOT EXISTS host_metrics (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	node_id TEXT NOT NULL REFERENCES monitor_nodes(id) ON DELETE CASCADE,
	ts_unix INTEGER NOT NULL,
	cpu_pct REAL NOT NULL DEFAULT 0,
	load_1 REAL NOT NULL DEFAULT 0,
	load_5 REAL NOT NULL DEFAULT 0,
	load_15 REAL NOT NULL DEFAULT 0,
	mem_used INTEGER NOT NULL DEFAULT 0,
	mem_total INTEGER NOT NULL DEFAULT 0,
	swap_used INTEGER NOT NULL DEFAULT 0,
	swap_total INTEGER NOT NULL DEFAULT 0,
	disk_used INTEGER NOT NULL DEFAULT 0,
	disk_total INTEGER NOT NULL DEFAULT 0,
	net_rx_bps INTEGER NOT NULL DEFAULT 0,
	net_tx_bps INTEGER NOT NULL DEFAULT 0,
	net_rx_total INTEGER NOT NULL DEFAULT 0,
	net_tx_total INTEGER NOT NULL DEFAULT 0,
	tcp_conns INTEGER NOT NULL DEFAULT 0,
	uptime_sec INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_host_metrics_node_ts ON host_metrics(node_id, ts_unix DESC);
CREATE INDEX IF NOT EXISTS idx_host_metrics_ts ON host_metrics(ts_unix);

CREATE TABLE IF NOT EXISTS alert_rules (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	rule_type TEXT NOT NULL,
	scope_json TEXT NOT NULL DEFAULT '{}',
	threshold REAL NOT NULL DEFAULT 0,
	consecutive INTEGER NOT NULL DEFAULT 1,
	cooldown_sec INTEGER NOT NULL DEFAULT 300,
	channel_ids_json TEXT NOT NULL DEFAULT '[]',
	notify_recovery INTEGER NOT NULL DEFAULT 1,
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS alert_channels (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	channel_type TEXT NOT NULL,
	config_json TEXT NOT NULL DEFAULT '{}',
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS alert_events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	rule_id TEXT DEFAULT NULL REFERENCES alert_rules(id) ON DELETE SET NULL,
	rule_name TEXT NOT NULL DEFAULT '',
	target_id TEXT NOT NULL DEFAULT '',
	target_name TEXT NOT NULL DEFAULT '',
	probe_node_id TEXT NOT NULL DEFAULT '',
	probe_node_name TEXT NOT NULL DEFAULT '',
	event_type TEXT NOT NULL,
	severity TEXT NOT NULL,
	title TEXT NOT NULL,
	detail TEXT NOT NULL DEFAULT '',
	metric_value REAL NOT NULL DEFAULT 0,
	ts_unix INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_alert_events_ts ON alert_events(ts_unix DESC);
CREATE INDEX IF NOT EXISTS idx_alert_events_target_ts ON alert_events(target_id, ts_unix DESC);
`,
	},
	{
		version: 2,
		sql: `
CREATE TABLE IF NOT EXISTS report_time_windows (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	slug TEXT NOT NULL DEFAULT '',
	start_minute INTEGER NOT NULL,
	end_minute INTEGER NOT NULL,
	is_baseline INTEGER NOT NULL DEFAULT 0,
	enabled INTEGER NOT NULL DEFAULT 1,
	auto_archive INTEGER NOT NULL DEFAULT 1,
	auto_notify INTEGER NOT NULL DEFAULT 0,
	channel_ids_json TEXT NOT NULL DEFAULT '[]',
	probe_scope TEXT NOT NULL DEFAULT 'all_aggregate',
	probe_node_ids_json TEXT NOT NULL DEFAULT '[]',
	sort_order INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_report_time_windows_sort ON report_time_windows(sort_order, created_at);

CREATE TABLE IF NOT EXISTS window_reports (
	id TEXT PRIMARY KEY,
	window_id TEXT NOT NULL,
	window_name TEXT NOT NULL,
	window_slug TEXT NOT NULL DEFAULT '',
	start_time TEXT NOT NULL,
	end_time TEXT NOT NULL,
	timezone TEXT NOT NULL DEFAULT 'Asia/Shanghai',
	report_date TEXT NOT NULL,
	is_weekend INTEGER NOT NULL DEFAULT 0,
	probe_node_id TEXT NOT NULL,
	probe_node_name TEXT NOT NULL DEFAULT '',
	from_unix INTEGER NOT NULL,
	to_unix INTEGER NOT NULL,
	trigger_source TEXT NOT NULL DEFAULT 'auto',
	notify_status TEXT NOT NULL DEFAULT 'skipped',
	notify_error TEXT NOT NULL DEFAULT '',
	server_count INTEGER NOT NULL DEFAULT 0,
	total_samples INTEGER NOT NULL DEFAULT 0,
	overall_uptime_pct REAL NOT NULL DEFAULT 0,
	overall_avg_ms REAL NOT NULL DEFAULT 0,
	overall_p95_ms REAL NOT NULL DEFAULT 0,
	overall_max_ms REAL NOT NULL DEFAULT 0,
	overall_jitter_ms REAL NOT NULL DEFAULT 0,
	overall_loss_pct REAL NOT NULL DEFAULT 0,
	total_outages INTEGER NOT NULL DEFAULT 0,
	total_route_changes INTEGER NOT NULL DEFAULT 0,
	stability_score REAL NOT NULL DEFAULT 0,
	stability_grade TEXT NOT NULL DEFAULT 'poor',
	vs_baseline_json TEXT NOT NULL DEFAULT '{}',
	vs_yesterday_json TEXT NOT NULL DEFAULT '{}',
	vs_7d_avg_json TEXT NOT NULL DEFAULT '{}',
	worst_server_id TEXT NOT NULL DEFAULT '',
	worst_server_name TEXT NOT NULL DEFAULT '',
	worst_delta_ms REAL NOT NULL DEFAULT 0,
	worst_delta_pct REAL NOT NULL DEFAULT 0,
	summary TEXT NOT NULL DEFAULT '',
	recommendations_json TEXT NOT NULL DEFAULT '[]',
	timeline_json TEXT NOT NULL DEFAULT '[]',
	servers_json TEXT NOT NULL DEFAULT '[]',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE(window_id, report_date, probe_node_id)
);

CREATE INDEX IF NOT EXISTS idx_window_reports_date ON window_reports(report_date DESC, to_unix DESC);
CREATE INDEX IF NOT EXISTS idx_window_reports_probe_date ON window_reports(probe_node_id, report_date DESC);
`,
	},
	{
		version: 3,
		sql: `
ALTER TABLE traceroute_snapshots ADD COLUMN entry_city TEXT NOT NULL DEFAULT '';
`,
	},
	{
		version: 4,
		sql: `
ALTER TABLE servers ADD COLUMN hidden INTEGER NOT NULL DEFAULT 0;
`,
	},
	{
		version: 5,
		sql: `
CREATE TABLE IF NOT EXISTS maintenance_state (
	key TEXT PRIMARY KEY,
	int_value INTEGER NOT NULL DEFAULT 0,
	text_value TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS latest_probe_samples (
	server_id TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
	probe_node_id TEXT NOT NULL REFERENCES monitor_nodes(id) ON DELETE CASCADE,
	sample_id INTEGER NOT NULL DEFAULT 0,
	ts_unix INTEGER NOT NULL,
	resolved_ip TEXT NOT NULL DEFAULT '',
	dns_ms REAL NOT NULL DEFAULT 0,
	tcp_min_ms REAL NOT NULL DEFAULT 0,
	tcp_avg_ms REAL NOT NULL DEFAULT 0,
	tcp_max_ms REAL NOT NULL DEFAULT 0,
	tcp_jitter_ms REAL NOT NULL DEFAULT 0,
	tcp_fail_pct REAL NOT NULL DEFAULT 0,
	icmp_min_ms REAL NOT NULL DEFAULT 0,
	icmp_avg_ms REAL NOT NULL DEFAULT 0,
	icmp_max_ms REAL NOT NULL DEFAULT 0,
	icmp_jitter_ms REAL NOT NULL DEFAULT 0,
	icmp_loss_pct REAL NOT NULL DEFAULT 0,
	http_status INTEGER NOT NULL DEFAULT 0,
	http_ms REAL NOT NULL DEFAULT 0,
	effective_ms REAL NOT NULL DEFAULT 0,
	effective_jitter_ms REAL NOT NULL DEFAULT 0,
	effective_loss_pct REAL NOT NULL DEFAULT 0,
	reachable INTEGER NOT NULL DEFAULT 0,
	error_msg TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (server_id, probe_node_id)
) WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS latest_traceroutes (
	server_id TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
	probe_node_id TEXT NOT NULL REFERENCES monitor_nodes(id) ON DELETE CASCADE,
	trace_id INTEGER NOT NULL DEFAULT 0,
	ts_unix INTEGER NOT NULL,
	resolved_ip TEXT NOT NULL DEFAULT '',
	entry_country TEXT NOT NULL DEFAULT '',
	entry_country_name TEXT NOT NULL DEFAULT '',
	entry_city TEXT NOT NULL DEFAULT '',
	entry_asn INTEGER NOT NULL DEFAULT 0,
	entry_org TEXT NOT NULL DEFAULT '',
	hop_count INTEGER NOT NULL DEFAULT 0,
	hops_json TEXT NOT NULL DEFAULT '[]',
	country_path_json TEXT NOT NULL DEFAULT '[]',
	carrier_tags_json TEXT NOT NULL DEFAULT '[]',
	primary_carrier TEXT NOT NULL DEFAULT '',
	is_detour INTEGER NOT NULL DEFAULT 0,
	detour_reason TEXT NOT NULL DEFAULT '',
	path_signature TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (server_id, probe_node_id)
) WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS latest_host_metrics (
	node_id TEXT PRIMARY KEY REFERENCES monitor_nodes(id) ON DELETE CASCADE,
	metric_id INTEGER NOT NULL DEFAULT 0,
	ts_unix INTEGER NOT NULL,
	cpu_pct REAL NOT NULL DEFAULT 0,
	load_1 REAL NOT NULL DEFAULT 0,
	load_5 REAL NOT NULL DEFAULT 0,
	load_15 REAL NOT NULL DEFAULT 0,
	mem_used INTEGER NOT NULL DEFAULT 0,
	mem_total INTEGER NOT NULL DEFAULT 0,
	swap_used INTEGER NOT NULL DEFAULT 0,
	swap_total INTEGER NOT NULL DEFAULT 0,
	disk_used INTEGER NOT NULL DEFAULT 0,
	disk_total INTEGER NOT NULL DEFAULT 0,
	net_rx_bps INTEGER NOT NULL DEFAULT 0,
	net_tx_bps INTEGER NOT NULL DEFAULT 0,
	net_rx_total INTEGER NOT NULL DEFAULT 0,
	net_tx_total INTEGER NOT NULL DEFAULT 0,
	tcp_conns INTEGER NOT NULL DEFAULT 0,
	uptime_sec INTEGER NOT NULL DEFAULT 0
) WITHOUT ROWID;

CREATE INDEX IF NOT EXISTS idx_probe_rollup_5m_probe_bucket ON probe_rollup_5m(probe_node_id, bucket_unix);
CREATE INDEX IF NOT EXISTS idx_probe_rollup_1h_probe_bucket ON probe_rollup_1h(probe_node_id, bucket_unix);
CREATE INDEX IF NOT EXISTS idx_window_reports_to_unix ON window_reports(to_unix);
CREATE INDEX IF NOT EXISTS idx_trace_probe_ts ON traceroute_snapshots(probe_node_id, ts_unix);

INSERT OR REPLACE INTO latest_probe_samples (
	server_id, probe_node_id, sample_id, ts_unix, resolved_ip, dns_ms,
	tcp_min_ms, tcp_avg_ms, tcp_max_ms, tcp_jitter_ms, tcp_fail_pct,
	icmp_min_ms, icmp_avg_ms, icmp_max_ms, icmp_jitter_ms, icmp_loss_pct,
	http_status, http_ms, effective_ms, effective_jitter_ms, effective_loss_pct,
	reachable, error_msg
)
SELECT p.server_id, p.probe_node_id, p.id, p.ts_unix, p.resolved_ip, p.dns_ms,
       p.tcp_min_ms, p.tcp_avg_ms, p.tcp_max_ms, p.tcp_jitter_ms, p.tcp_fail_pct,
       p.icmp_min_ms, p.icmp_avg_ms, p.icmp_max_ms, p.icmp_jitter_ms, p.icmp_loss_pct,
       p.http_status, p.http_ms, p.effective_ms, p.effective_jitter_ms, p.effective_loss_pct,
       p.reachable, p.error_msg
FROM probe_samples p
INNER JOIN (
	SELECT server_id, probe_node_id, MAX(id) AS max_id
	FROM probe_samples
	GROUP BY server_id, probe_node_id
) latest ON p.id = latest.max_id;

INSERT OR REPLACE INTO latest_traceroutes (
	server_id, probe_node_id, trace_id, ts_unix, resolved_ip,
	entry_country, entry_country_name, entry_city, entry_asn, entry_org,
	hop_count, hops_json, country_path_json, carrier_tags_json,
	primary_carrier, is_detour, detour_reason, path_signature
)
SELECT t.server_id, t.probe_node_id, t.id, t.ts_unix, t.resolved_ip,
       t.entry_country, t.entry_country_name, t.entry_city, t.entry_asn, t.entry_org,
       t.hop_count, t.hops_json, t.country_path_json, t.carrier_tags_json,
       t.primary_carrier, t.is_detour, t.detour_reason, t.path_signature
FROM traceroute_snapshots t
INNER JOIN (
	SELECT server_id, probe_node_id, MAX(id) AS max_id
	FROM traceroute_snapshots
	GROUP BY server_id, probe_node_id
) latest ON t.id = latest.max_id;

INSERT OR REPLACE INTO latest_host_metrics (
	node_id, metric_id, ts_unix, cpu_pct, load_1, load_5, load_15,
	mem_used, mem_total, swap_used, swap_total,
	disk_used, disk_total, net_rx_bps, net_tx_bps,
	net_rx_total, net_tx_total, tcp_conns, uptime_sec
)
SELECT h.node_id, h.id, h.ts_unix, h.cpu_pct, h.load_1, h.load_5, h.load_15,
       h.mem_used, h.mem_total, h.swap_used, h.swap_total,
       h.disk_used, h.disk_total, h.net_rx_bps, h.net_tx_bps,
       h.net_rx_total, h.net_tx_total, h.tcp_conns, h.uptime_sec
FROM host_metrics h
INNER JOIN (
	SELECT node_id, MAX(id) AS max_id
	FROM host_metrics
	GROUP BY node_id
) latest ON h.id = latest.max_id;
`,
	},
}

func runMigrations(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS schema_migrations (
	version INTEGER PRIMARY KEY,
	applied_at TEXT NOT NULL
)`); err != nil {
		return fmt.Errorf("create schema_migrations table: %w", err)
	}

	for _, m := range schemaMigrations {
		var count int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(1) FROM schema_migrations WHERE version = ?`, m.version).Scan(&count); err != nil {
			return fmt.Errorf("check migration %d: %w", m.version, err)
		}
		if count > 0 {
			continue
		}

		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration %d: %w", m.version, err)
		}
		if _, err := tx.ExecContext(ctx, m.sql); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("apply migration %d: %w", m.version, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`, m.version, time.Now().UTC().Format(time.RFC3339)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %d: %w", m.version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %d: %w", m.version, err)
		}
	}
	return nil
}
