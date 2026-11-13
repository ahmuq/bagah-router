import { describe, expect, it } from 'bun:test'
import { familyLabels, groupModelsByFamily, modelFamily, OTHER_FAMILY } from './modelFamilies'

describe('modelFamily', () => {
  it('reads the family from the model id when no vendor path is present', () => {
    expect(modelFamily('claude-opus-5-5')).toBe('Claude')
    expect(modelFamily('gemini-4-argon-high')).toBe('Gemini')
    expect(modelFamily('deepseek-v4-pro-max')).toBe('DeepSeek')
    expect(modelFamily('muse-spark-1.2')).toBe('Muse')
    expect(modelFamily('gpt-6.1-terra')).toBe('OpenAI')
    expect(modelFamily('glm-5.3-flash')).toBe('GLM')
  })

  it('prefers a vendor path segment over the naming of the model', () => {
    // The relay path names the lab even though the id alone would not say it.
    expect(modelFamily('ahmuq/river/deepseek-ai/DeepSeek-V4.1-Flash-1017')).toBe('DeepSeek')
    expect(modelFamily('ahmuq/river/z-ai/GLM-5.3-Flash')).toBe('GLM')
    expect(modelFamily('openrouter/anthropic/claude-sonnet-4-5')).toBe('Claude')
    expect(modelFamily('google/gemini-4-carbon')).toBe('Gemini')
  })

  it('groups a custom node by family, not by the node prefix', () => {
    // This is the case the feature exists for: one prefix, several labs.
    const ids = [
      'ahmuq/river/deepseek-ai/DeepSeek-V4.1-Flash-1017',
      'ahmuq/river/z-ai/GLM-5.3-Flash',
      'ahmuq/MiniMax-M2.7',
      'ahmuq/qwen-3-max',
    ]
    expect(ids.map(modelFamily)).toEqual(['DeepSeek', 'GLM', 'MiniMax', 'Qwen'])
  })

  it('treats a registered provider as its vendor', () => {
    expect(modelFamily('openai/gpt-4o')).toBe('OpenAI')
    expect(modelFamily('deepseek/deepseek-chat')).toBe('DeepSeek')
    expect(modelFamily('mistral/mistral-large-latest')).toBe('Mistral')
  })

  it('separates gpt-oss from a plain gpt id only by its own rule', () => {
    // Both are OpenAI models; the point is that the prefix rules do not throw
    // the alternative naming into Other.
    expect(modelFamily('openai/gpt-oss-120b')).toBe('OpenAI')
    expect(modelFamily('gpt-oss-120b-medium')).toBe('OpenAI')
  })

  it('reports Other for an id nothing recognises, and for empty input', () => {
    expect(modelFamily('space-bunny-free')).toBe(OTHER_FAMILY)
    expect(modelFamily('e2e/allowed-model')).toBe(OTHER_FAMILY)
    expect(modelFamily('')).toBe(OTHER_FAMILY)
    expect(modelFamily('   ')).toBe(OTHER_FAMILY)
  })

  it('does not confuse a provider prefix that merely starts with a vendor name', () => {
    // "googleplay" is not Google; a segment must match exactly.
    expect(modelFamily('googleplay/some-model')).toBe(OTHER_FAMILY)
  })

  it('is case-insensitive on both the path and the id', () => {
    expect(modelFamily('AHMUQ/River/DeepSeek-AI/DeepSeek-V4')).toBe('DeepSeek')
    expect(modelFamily('Claude-Opus-5-5')).toBe('Claude')
  })
})

describe('groupModelsByFamily', () => {
  it('groups ids and sorts families alphabetically with Other last', () => {
    const groups = groupModelsByFamily([
      'mystery-model',
      'ahmuq/river/z-ai/GLM-5.3-Flash',
      'claude-opus-5-5',
      'ahmuq/river/deepseek-ai/DeepSeek-V4.1-Flash-1017',
      'gemini-4-argon',
    ])
    // Alphabetical, case-insensitively: "Gemini" sorts before "GLM".
    expect(groups.map((g) => g.family)).toEqual([
      'Claude',
      'DeepSeek',
      'Gemini',
      'GLM',
      OTHER_FAMILY,
    ])
  })

  it('keeps every id and preserves the caller order inside a family', () => {
    const ids = ['deepseek-v4-pro', 'deepseek-chat', 'claude-opus-5-5']
    const groups = groupModelsByFamily(ids)
    const deepseek = groups.find((g) => g.family === 'DeepSeek')
    expect(deepseek?.ids).toEqual(['deepseek-v4-pro', 'deepseek-chat'])
    expect(groups.reduce((n, g) => n + g.ids.length, 0)).toBe(ids.length)
  })

  it('returns nothing for an empty list', () => {
    expect(groupModelsByFamily([])).toEqual([])
  })
})

describe('familyLabels', () => {
  it('shortens to the model id because the family header names the vendor', () => {
    const labels = familyLabels([
      'ahmuq/river/deepseek-ai/DeepSeek-V4.1-Flash-1017',
      'deepseek/deepseek-chat',
    ])
    expect(labels.get('ahmuq/river/deepseek-ai/DeepSeek-V4.1-Flash-1017')).toBe('DeepSeek-V4.1-Flash-1017')
    expect(labels.get('deepseek/deepseek-chat')).toBe('deepseek-chat')
  })

  it('keeps the full id when shortening would make two rows look identical', () => {
    const labels = familyLabels(['openai/gpt-4o', 'azure-openai/gpt-4o', 'openai/gpt-4o-mini'])
    expect(labels.get('openai/gpt-4o')).toBe('openai/gpt-4o')
    expect(labels.get('azure-openai/gpt-4o')).toBe('azure-openai/gpt-4o')
    // Unambiguous ids still shorten, so only the colliding pair pays the cost.
    expect(labels.get('openai/gpt-4o-mini')).toBe('gpt-4o-mini')
  })

  it('leaves a bare id alone', () => {
    expect(familyLabels(['space-bunny-free']).get('space-bunny-free')).toBe('space-bunny-free')
  })
})
