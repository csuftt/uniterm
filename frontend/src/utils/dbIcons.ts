// Vendor marks for database connections: the connection tree, tabs, start-page
// cards and the DB tree all render one icon per database type instead of the
// single generic Database glyph every SQL type used to share.
//
// Two tiers:
//   - real vendor logos (devicon, brand colours baked into the SVG) for the
//     databases with a recognizable mark: MySQL's dolphin, PostgreSQL's
//     elephant, Oracle, SQL Server, SQLite, MariaDB, Redis, MongoDB,
//     Elasticsearch, ClickHouse, YugabyteDB;
//   - a coloured letter badge for everything else (DM, TiDB, OceanBase,
//     GBase family, Kingbase, openGauss, …) — no reliable freely-licensed
//     SVG exists for most of them, and a badge still tells two connections
//     apart at a glance.
//
// Anything unmapped falls through to the classic lucide icon, so new dbTypes
// keep working before an icon is added.
import mysqlSvg from '../assets/dbicons/mysql.svg?raw'
import mariadbSvg from '../assets/dbicons/mariadb.svg?raw'
import postgresqlSvg from '../assets/dbicons/postgresql.svg?raw'
import oracleSvg from '../assets/dbicons/oracle.svg?raw'
import sqlserverSvg from '../assets/dbicons/microsoftsqlserver.svg?raw'
import sqliteSvg from '../assets/dbicons/sqlite.svg?raw'
import redisSvg from '../assets/dbicons/redis.svg?raw'
import mongodbSvg from '../assets/dbicons/mongodb.svg?raw'
import elasticsearchSvg from '../assets/dbicons/elasticsearch.svg?raw'
import clickhouseSvg from '../assets/dbicons/clickhouse.svg?raw'
import yugabytedbSvg from '../assets/dbicons/yugabytedb.svg?raw'
import opensearchSvg from '../assets/dbicons/opensearch.svg?raw'
import kafkaSvg from '../assets/dbicons/kafka.svg?raw'
import pulsarSvg from '../assets/dbicons/pulsar.svg?raw'

export interface DbVendorBadge {
  text: string
  color: string
}

// Keyed by connection type for the standalone NoSQL types and by dbType for
// the SQL family; lookup checks dbType first, then the bare type.
const VENDOR_SVGS: Record<string, string> = {
  mysql: mysqlSvg,
  mariadb: mariadbSvg,
  postgres: postgresqlSvg,
  postgresql: postgresqlSvg,
  oracle: oracleSvg,
  sqlserver: sqlserverSvg,
  mssql: sqlserverSvg,
  sqlite: sqliteSvg,
  redis: redisSvg,
  mongodb: mongodbSvg,
  elasticsearch: elasticsearchSvg,
  clickhouse: clickhouseSvg,
  yugabytedb: yugabytedbSvg,
  opensearch: opensearchSvg,
  kafka: kafkaSvg,
  pulsar: pulsarSvg,
}

const VENDOR_BADGES: Record<string, DbVendorBadge> = {
  dm: { text: 'DM', color: '#E60012' },              // 达梦 dameng
  tidb: { text: 'Ti', color: '#DC150B' },
  oceanbase: { text: 'OB', color: '#0074DE' },
  doris: { text: 'D', color: '#38A4DC' },            // Apache Doris
  starrocks: { text: 'SR', color: '#2170C8' },
  gbase8a: { text: '8a', color: '#1B6CB8' },
  gbase8c: { text: '8c', color: '#1B6CB8' },
  gbase8s: { text: '8s', color: '#1B6CB8' },
  greatsql: { text: 'GS', color: '#E4393C' },        // MySQL-family fork
  goldendb: { text: 'GD', color: '#A6192E' },        // ZTE GoldenDB
  greenplum: { text: 'GP', color: '#80BA27' },       // PostgreSQL family
  kingbase: { text: 'KB', color: '#C8102E' },
  opengauss: { text: 'OG', color: '#2452A0' },
  cockroachdb: { text: 'CR', color: '#6933FF' },
  highgo: { text: 'HG', color: '#0A6EB4' },
  vastbase: { text: 'VB', color: '#1F5FA8' },
  cloudberry: { text: 'CB', color: '#F58220' },
  rqlite: { text: 'RQ', color: '#4BAE4F' },
}

function lookupKeys(dbType?: string, type?: string): string[] {
  const keys: string[] = []
  const db = (dbType || '').trim().toLowerCase()
  const t = (type || '').trim().toLowerCase()
  if (db) keys.push(db)
  // The standalone NoSQL types carry their vendor in type itself.
  if (t && t !== 'database' && t !== db) keys.push(t)
  return keys
}

/** Raw SVG markup for the database vendor mark, or null. */
export function dbVendorSvg(dbType?: string, type?: string): string | null {
  for (const key of lookupKeys(dbType, type)) {
    const svg = VENDOR_SVGS[key]
    if (svg) return svg
  }
  return null
}

/** Letter-badge fallback for databases without a vendor logo, or null. */
export function dbVendorBadge(dbType?: string, type?: string): DbVendorBadge | null {
  for (const key of lookupKeys(dbType, type)) {
    const badge = VENDOR_BADGES[key]
    if (badge) return badge
  }
  return null
}