/**
 * Which model family an id belongs to.
 *
 * The dashboard used to group model ids by their first path segment, which is
 * the *connection* prefix, not the model. That reads correctly for a registered
 * provider (`openai/gpt-4o` → "openai") and wrongly for everything else: a
 * custom node with prefix `ahmuq` serving a relay path
 * (`ahmuq/river/deepseek-ai/DeepSeek-V4.1-Flash-1017`) put DeepSeek, GLM and
 * MiniMax into a single bucket named "ahmuq", which is the one thing an operator
 * already knows. The family is a property of the model, so it is read from the
 * model and from any vendor segment in front of it.
 *
 * Order matters. Vendor path segments are checked before the model name because
 * they are the deliberate declaration (`z-ai/GLM-5.3-Flash` says the lab even
 * when the model id is unhelpful), and the more specific ids are checked before
 * the generic ones so `gpt-oss-120b` does not fall through a `gpt-` rule to
 * "OpenAI" before an "OSS" rule could claim it.
 */

/** Display label for a model whose vendor the id does not reveal. */
export const OTHER_FAMILY = 'Other'

interface FamilyRule {
  family: string
  /** Matched against a whole path segment, lowercased. */
  segments?: string[]
  /** Matched against the start of the model id, lowercased. */
  prefixes?: string[]
}

// Path segments that name a vendor. These appear in relay-style ids
// (`river/deepseek-ai/...`, `openrouter/anthropic/...`) where the leading
// segment is the connection and the vendor sits one or two levels in.
const FAMILY_RULES: FamilyRule[] = [
  { family: 'DeepSeek', segments: ['deepseek-ai', 'deepseek'], prefixes: ['deepseek'] },
  { family: 'GLM', segments: ['z-ai', 'zhipu', 'zhipu-ai', 'bigmodel'], prefixes: ['glm', 'zhipu'] },
  { family: 'Qwen', segments: ['qwen', 'alibaba', 'alibaba-cloud', 'tongyi'], prefixes: ['qwen', 'qwq', 'tongyi'] },
  { family: 'Kimi', segments: ['moonshot', 'moonshot-ai'], prefixes: ['kimi', 'moonshot'] },
  { family: 'MiniMax', segments: ['minimax', 'minimax-ai'], prefixes: ['minimax', 'abab'] },
  { family: 'Claude', segments: ['anthropic', 'claude'], prefixes: ['claude'] },
  { family: 'Gemini', segments: ['google', 'google-ai', 'gemini'], prefixes: ['gemini', 'gemma', 'palm'] },
  { family: 'OpenAI', segments: ['openai', 'azure-openai'], prefixes: ['gpt', 'o1', 'o3', 'o4', 'chatgpt', 'dall-e', 'text-embedding'] },
  { family: 'Grok', segments: ['xai', 'x-ai', 'grok'], prefixes: ['grok'] },
  { family: 'Llama', segments: ['meta', 'meta-llama', 'llama'], prefixes: ['llama', 'codellama'] },
  { family: 'Mistral', segments: ['mistral', 'mistral-ai', 'mistralai'], prefixes: ['mistral', 'mixtral', 'codestral', 'magistral'] },
  { family: 'Command', segments: ['cohere'], prefixes: ['command', 'embed-english', 'embed-multilingual'] },
  { family: 'Muse', segments: ['muse'], prefixes: ['muse'] },
  { family: 'Nemotron', segments: ['nvidia'], prefixes: ['nemotron'] },
  { family: 'Phi', segments: ['microsoft'], prefixes: ['phi'] },
  { family: 'Yi', segments: ['01-ai', 'yi'], prefixes: ['yi-'] },
  { family: 'Doubao', segments: ['bytedance', 'volcengine', 'doubao'], prefixes: ['doubao', 'seed-'] },
  { family: 'Ernie', segments: ['baidu'], prefixes: ['ernie'] },
  { family: 'Hunyuan', segments: ['tencent'], prefixes: ['hunyuan'] },
  { family: 'Spark', segments: ['iflytek'], prefixes: ['spark'] },
  { family: 'Mercury', segments: ['inception', 'inception-ai'], prefixes: ['mercury'] },
  { family: 'Codestral', prefixes: ['codestral'] },
]

/**
 * Group a model id by the family that produced it.
 *
 * A vendor segment anywhere in the path wins over the model name, because the
 * path is an explicit statement and the name is often a nickname. When no
 * segment matches, the model id itself is tried — that is what carries ids from
 * providers that do not publish a vendor path at all (`claude-opus-5-5`,
 * `muse-spark-1.2`).
 */
export function modelFamily(id: string): string {
  const trimmed = id.trim()
  if (!trimmed) return OTHER_FAMILY

  const segments = trimmed.toLowerCase().split('/')
  // The last segment is the model id, and the ones before it are connection or
  // vendor path. A vendor is normally declared once, so a single pass over the
  // path segments (in order) is enough, and the first hit is the most specific
  // because the rules are ordered.
  for (const rule of FAMILY_RULES) {
    if (!rule.segments) continue
    for (const segment of segments) {
      if (rule.segments.includes(segment)) return rule.family
    }
  }

  const name = segments[segments.length - 1] ?? ''
  for (const rule of FAMILY_RULES) {
    if (!rule.prefixes) continue
    for (const prefix of rule.prefixes) {
      if (name.startsWith(prefix)) return rule.family
    }
  }

  return OTHER_FAMILY
}

export interface FamilyGroup {
  family: string
  ids: string[]
}

export interface FamilyItemGroup<T> {
  family: string
  items: T[]
}

/**
 * Group arbitrary rows into sorted families, with `Other` last.
 *
 * It goes last because it is the residue: an operator scanning the list is
 * looking for the family they named, and a bucket of unclassified rows in the
 * middle pushes every real family down. Rows inside a family keep their incoming
 * order, so each caller's own sort still decides what a reader sees first.
 */
export function groupByFamily<T>(items: readonly T[], keyOf: (item: T) => string): FamilyItemGroup<T>[] {
  const groups = new Map<string, T[]>()
  for (const item of items) {
    const family = modelFamily(keyOf(item))
    const list = groups.get(family)
    if (list) list.push(item)
    else groups.set(family, [item])
  }
  return [...groups]
    .map(([family, familyItems]) => ({ family, items: familyItems }))
    .sort((a, b) => {
      if (a.family === OTHER_FAMILY) return 1
      if (b.family === OTHER_FAMILY) return -1
      return a.family.localeCompare(b.family)
    })
}

/** Group model ids by family. */
export function groupModelsByFamily(ids: readonly string[]): FamilyGroup[] {
  return groupByFamily(ids, (id) => id).map((group) => ({ family: group.family, ids: group.items }))
}

/**
 * Short label for each id inside one family, keyed by the full id.
 *
 * The family header already names the vendor, so repeating it on every row
 * (`anthropic/claude-opus-5-5` under "Claude") is noise. The model's own id is
 * the last path segment — but two connections can serve the same model
 * (`openai/gpt-4o` and `azure-openai/gpt-4o`), and collapsing both to `gpt-4o`
 * leaves two identical rows that are impossible to tell apart. A label that
 * would repeat keeps its full id instead.
 */
export function familyLabels(ids: readonly string[]): Map<string, string> {
  const labels = new Map<string, string>()
  const counts = new Map<string, number>()
  for (const id of ids) {
    const short = id.slice(id.lastIndexOf('/') + 1)
    counts.set(short, (counts.get(short) ?? 0) + 1)
  }
  for (const id of ids) {
    const short = id.slice(id.lastIndexOf('/') + 1)
    labels.set(id, (counts.get(short) ?? 0) > 1 ? id : short)
  }
  return labels
}
