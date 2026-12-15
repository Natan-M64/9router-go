### Dashboard
- Reorder the visible connection against its visible neighbour even when other rows are hidden by a filter.
- Keep reorder controls disabled through refresh, make repeated directional requests idempotent, and return sanitized connection rows.
- Serialize concurrent PostgreSQL reorder requests for the same provider pool and retry transient SQLite contention with a bounded, cancellable transaction retry.
