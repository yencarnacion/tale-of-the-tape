# Workspace data-safety rules

## Tags and journal data

- Before running or implementing any operation that could delete tag
  definitions, trade-to-tag assignments, trade notes, or day notes, inspect
  and report the exact records at risk to the user.
- Warn the user explicitly that the proposed action can delete those records
  and wait for clear confirmation before making the change.
- After confirmation and before the destructive operation, create and verify a
  SQLite backup unless the user explicitly declines one.
- Do not treat a general request to import, rebuild, reconcile, or recalculate
  data as permission to delete tags or journal data.
- Prefer identity-preserving updates. Invalidate or replace only records whose
  underlying execution membership actually changed.

## Public repository privacy

- Treat all tracked and unignored files as public. Use wholly synthetic fixtures,
  never actual broker rows, account identifiers, trading results or journal text.
- Keep private statements, analysis, screenshots and databases in ignored local
  directories. Do not print private page contents or credentials in test logs.
