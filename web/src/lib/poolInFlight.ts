/**
 * Live in-flight counts per proxy pool.
 *
 * The tracker counts in-flight requests per ACCOUNT (a connection id), and the
 * usage stream already carries that map as `pending.byAccount`. A pool's own
 * number is the sum of its bound connections' counts — no new endpoint and no
 * new tracking, just the join the dashboard can do from data it already has.
 *
 * A binding can live in two places and both are real:
 *   - the connection's own data blob (`proxyPoolId`, optionally nested under
 *     `providerSpecificData`), which is a per-connection override;
 *   - the provider's routing settings (`providerStrategies[provider].proxyPoolId`),
 *     which is how the dashboard binds a pool to a provider as a whole — the
 *     same setting `boundConnectionCount` counts through.
 */

export interface PoolBindingConnection {
  readonly id: string
  readonly provider: string
  readonly data?: string | null
}

export type ProviderStrategies = Record<string, { proxyPoolId?: string } | undefined>

/** The pool one connection egresses through, or '' when it goes direct. */
export function poolForConnection(
  connection: PoolBindingConnection,
  strategies: ProviderStrategies | null | undefined,
  aliasFor: (provider: string) => string | undefined,
): string {
  if (connection.data) {
    try {
      const parsed = JSON.parse(connection.data) as {
        proxyPoolId?: string
        providerSpecificData?: { proxyPoolId?: string }
      }
      const own = parsed.proxyPoolId || parsed.providerSpecificData?.proxyPoolId
      if (own) return own
    } catch {
      // A malformed blob simply has no pool of its own; the provider setting
      // below may still bind one.
    }
  }
  if (!strategies) return ''
  const direct = strategies[connection.provider]?.proxyPoolId
  if (direct) return direct
  // A setting can be stored under either spelling of the same provider: the
  // dashboard writes the canonical id, while several cards key it by the short
  // alias the provider is shown as. Try the alias, then every key whose alias
  // resolves back to this provider.
  const alias = aliasFor(connection.provider)
  if (alias && strategies[alias]?.proxyPoolId) return strategies[alias].proxyPoolId
  for (const [key, value] of Object.entries(strategies)) {
    if (value?.proxyPoolId && aliasFor(key) === connection.provider) return value.proxyPoolId
  }
  return ''
}

/**
 * Folds `pending.byAccount` into a per-pool count.
 *
 * `byAccount` is `{connectionId: {modelKey: count}}`. Accounts that are not in
 * the connection list are skipped rather than dropped silently into a bucket:
 * a share/child key's egress is recorded under its own connection, and an
 * unknown id has no pool to attribute.
 */
export function poolInFlightFrom(
  byAccount: Record<string, Record<string, number>> | null | undefined,
  connections: readonly PoolBindingConnection[],
  strategies: ProviderStrategies | null | undefined,
  aliasFor: (provider: string) => string | undefined,
): Record<string, number> {
  if (!byAccount) return {}
  const byId = new Map(connections.map((c) => [c.id, c]))
  const out: Record<string, number> = {}
  for (const [connectionId, models] of Object.entries(byAccount)) {
    const connection = byId.get(connectionId)
    if (!connection) continue
    const poolId = poolForConnection(connection, strategies, aliasFor)
    if (!poolId) continue
    let total = 0
    for (const count of Object.values(models ?? {})) {
      if (typeof count === 'number' && count > 0) total += count
    }
    if (total > 0) out[poolId] = (out[poolId] ?? 0) + total
  }
  return out
}
