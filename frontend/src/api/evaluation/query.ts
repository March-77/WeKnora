export type EvaluationQueryValue = string | number | boolean | null | undefined

export function buildEvaluationQuery(params: Record<string, EvaluationQueryValue> = {}): string {
  const query = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === null || value === '') continue
    query.set(key, String(value))
  }
  const encoded = query.toString()
  return encoded ? `?${encoded}` : ''
}
