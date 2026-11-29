export function instanceRates(previous, current) {
  if (!previous || !current) return null;
  const seconds = (current.sampled_at_ms - previous.sampled_at_ms) / 1000;
  if (!(seconds > 0) || seconds > 10) return null;
  if (previous.pid && current.pid && previous.pid !== current.pid) return null;

  const rate = (key, scale = 1) => {
    const before = previous[key];
    const after = current[key];
    return Number.isFinite(before) && Number.isFinite(after) && after >= before
      ? (after - before) / seconds / scale
      : null;
  };
  return {
    cpu: rate('cpu_usage_ns', 10_000_000),
    rx: rate('rx_bytes'),
    tx: rate('tx_bytes'),
  };
}

const byteUnits = ['B/s', 'KB/s', 'MB/s', 'GB/s', 'TB/s', 'PB/s'];

export function formatByteRate(value, locale) {
  let unit = 0;
  while (value >= 1000 && unit < byteUnits.length - 1) {
    value /= 1000;
    unit += 1;
  }
  return `${value.toLocaleString(locale, { maximumFractionDigits: unit ? 2 : 0 })} ${byteUnits[unit]}`;
}

export function formatInstanceUptime(startedAt, sampledAt, locale) {
  const start = Date.parse(startedAt);
  if (!Number.isFinite(start) || !Number.isFinite(sampledAt) || sampledAt < start) return null;
  let seconds = Math.floor((sampledAt - start) / 1000);
  const parts = [];
  for (const [unit, size] of [['day', 86400], ['hour', 3600], ['minute', 60], ['second', 1]]) {
    const amount = Math.floor(seconds / size);
    seconds %= size;
    if (amount || (unit === 'second' && parts.length === 0)) {
      parts.push(new Intl.NumberFormat(locale, { style: 'unit', unit, unitDisplay: 'short' }).format(amount));
    }
    if (parts.length === 2) break;
  }
  return parts.join(' ');
}
