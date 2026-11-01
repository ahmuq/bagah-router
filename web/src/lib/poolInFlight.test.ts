import { describe, expect, it } from 'bun:test'
import { poolForConnection, poolInFlightFrom } from './poolInFlight'

const conn = (id: string, provider: string, data: string | null = null) => ({ id, provider, data })
const alias = (provider: string) => ({ opencode: 'oc', antigravity: 'ag' })[provider]

describe('poolForConnection', () => {
  it('prefers the connection override, nested or top level', () => {
    expect(poolForConnection(conn('c1', 'p', '{"proxyPoolId":"pool-top"}'), null, alias)).toBe('pool-top')
    expect(
      poolForConnection(conn('c1', 'p', '{"providerSpecificData":{"proxyPoolId":"pool-nested"}}'), null, alias),
    ).toBe('pool-nested')
  })

  it('falls back to the provider setting, through the dashboard alias', () => {
    const strategies = { opencode: { proxyPoolId: 'pool-provider' } }
    expect(poolForConnection(conn('c1', 'opencode'), strategies, alias)).toBe('pool-provider')
    expect(poolForConnection(conn('c2', 'oc'), strategies, alias)).toBe('pool-provider')
  })

  it('reports no pool for a direct connection and a malformed blob', () => {
    expect(poolForConnection(conn('c1', 'p'), { p: {} }, alias)).toBe('')
    expect(poolForConnection(conn('c1', 'p', '{oops'), null, alias)).toBe('')
  })
})

describe('poolInFlightFrom', () => {
  const connections = [
    conn('c1', 'tokenharbor', '{"proxyPoolId":"impulse"}'),
    conn('c2', 'tokenharbor', '{"proxyPoolId":"impulse"}'),
    conn('c3', 'opencode'),
    conn('c4', 'direct-provider'),
  ]
  const strategies = { opencode: { proxyPoolId: 'zen' } }

  it('sums a pool across every connection bound to it', () => {
    const got = poolInFlightFrom(
      { c1: { 'm (tokenharbor)': 2 }, c2: { 'm (tokenharbor)': 1 } },
      connections,
      strategies,
      alias,
    )
    expect(got).toEqual({ impulse: 3 })
  })

  it('attributes a provider-bound connection through the alias', () => {
    expect(poolInFlightFrom({ c3: { 'm (opencode)': 4 } }, connections, strategies, alias)).toEqual({ zen: 4 })
  })

  it('skips accounts with no pool and unknown accounts', () => {
    const got = poolInFlightFrom(
      { c4: { m: 5 }, ghost: { m: 9 }, c1: { m: 1 } },
      connections,
      strategies,
      alias,
    )
    expect(got).toEqual({ impulse: 1 })
  })

  it('ignores zero and negative counters, and an empty payload', () => {
    expect(poolInFlightFrom({ c1: { m: 0 } }, connections, strategies, alias)).toEqual({})
    expect(poolInFlightFrom({}, connections, strategies, alias)).toEqual({})
    expect(poolInFlightFrom(null, connections, strategies, alias)).toEqual({})
  })
})
