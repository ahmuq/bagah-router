import { describe, expect, it } from 'bun:test'
import { formatProbeDuration, probeFailureToast, probeSuccessToast } from './probeToast'

describe('formatProbeDuration', () => {
  it('renders sub-second probes in milliseconds and the rest in seconds', () => {
    expect(formatProbeDuration(0)).toBe('0ms')
    expect(formatProbeDuration(820)).toBe('820ms')
    expect(formatProbeDuration(1000)).toBe('1.0s')
    expect(formatProbeDuration(12_345)).toBe('12.3s')
  })

  it('renders a missing measurement as the em dash rather than NaN', () => {
    expect(formatProbeDuration(undefined)).toBe('—')
    expect(formatProbeDuration(null)).toBe('—')
    expect(formatProbeDuration(Number.NaN)).toBe('—')
  })
})

describe('probeFailureToast', () => {
  it('names the probed model and keeps the upstream sentence verbatim', () => {
    const toast = probeFailureToast('deepseek', 'deepseek-chat', 'HTTP 429: rate limited')
    expect(toast.title).toBe('deepseek/deepseek-chat probe failed')
    expect(toast.detail).toBe('HTTP 429: rate limited')
    expect(toast.copyText).toBe('deepseek/deepseek-chat probe failed\nHTTP 429: rate limited')
  })

  it('never renders an empty body', () => {
    expect(probeFailureToast('p', 'm', '   ').detail).toBe('Unknown error')
    expect(probeFailureToast('p', 'm', null).detail).toBe('Unknown error')
  })
})

describe('probeSuccessToast', () => {
  it('reports the latency and the upstream model beside the sample', () => {
    const toast = probeSuccessToast('p', 'm', 820, 'Hello there', 'other-model')
    expect(toast.title).toBe('p/m · END 820ms')
    expect(toast.detail).toBe('Upstream answered as other-model\nHello there')
    expect(toast.copyText).toContain('p/m · END 820ms')
  })

  it('says so when a passing probe returned no text', () => {
    expect(probeSuccessToast('p', 'm', 1500, '', '').detail).toBe('No sample text in the response.')
  })

  it('does not invent a reported model', () => {
    expect(probeSuccessToast('p', 'm', 10, 'ok', undefined).detail).not.toContain('Upstream answered')
  })
})
