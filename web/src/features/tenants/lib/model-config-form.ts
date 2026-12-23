/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import type { JSONObject, ModelLimitMap } from '../types'
import { parseJsonObjectValue } from './tenant-form'

export type ModelConfigRow = {
  model: string
  value: string
}

/** 新配置的模型从一个空 JSON 对象开始扩展。 */
export const MODEL_PARAMS_DEFAULT = '{}'

/** 已知模型在前，追加已配置但不在列表中的模型并去重。 */
export function collectModelNames(
  models: string[],
  rows: readonly ModelConfigRow[]
): string[] {
  const seen = new Set<string>()
  const names: string[] = []
  for (const raw of [...models, ...rows.map((row) => row.model)]) {
    const name = raw.trim()
    if (!name || seen.has(name)) continue
    seen.add(name)
    names.push(name)
  }
  return names
}

/** 更新单个模型的配置值；值为空时移除该模型的配置。 */
export function updateModelConfigRow(
  rows: readonly ModelConfigRow[],
  model: string,
  value: string
): ModelConfigRow[] {
  const name = model.trim()
  if (!name) return [...rows]
  if (!value.trim()) return rows.filter((row) => row.model !== name)
  if (!rows.some((row) => row.model === name)) {
    return [...rows, { model: name, value }]
  }
  return rows.map((row) => (row.model === name ? { ...row, value } : row))
}

export function parseModelLimitRows(raw: string): ModelConfigRow[] {
  const parsed = parseJsonObjectValue(raw)
  if (!parsed) return []
  const rows: ModelConfigRow[] = []
  for (const [model, limit] of Object.entries(parsed)) {
    const name = model.trim()
    if (!name) continue
    rows.push({
      model: name,
      value:
        typeof limit === 'number' && Number.isFinite(limit)
          ? String(limit)
          : '',
    })
  }
  return rows
}

export function serializeModelLimitRows(rows: ModelConfigRow[]): string {
  const limits: ModelLimitMap = {}
  for (const row of rows) {
    const model = row.model.trim()
    if (!model) continue
    const value = row.value.trim()
    if (!value) continue
    const limit = Number(value)
    if (Number.isFinite(limit)) limits[model] = limit
  }
  if (Object.keys(limits).length === 0) return ''
  return JSON.stringify(limits)
}

export function parseModelCustomParamRows(raw: string): ModelConfigRow[] {
  const parsed = parseJsonObjectValue(raw)
  if (!parsed) return []
  const rows: ModelConfigRow[] = []
  for (const [model, params] of Object.entries(parsed)) {
    const name = model.trim()
    if (!name) continue
    rows.push({ model: name, value: JSON.stringify(params, null, 2) ?? '' })
  }
  return rows
}

export function serializeModelCustomParamRows(rows: ModelConfigRow[]): string {
  const params: JSONObject = {}
  for (const row of rows) {
    const model = row.model.trim()
    if (!model) continue
    const value = row.value.trim()
    if (!value) {
      params[model] = {}
      continue
    }
    try {
      params[model] = JSON.parse(value)
    } catch {
      // Keep invalid drafts as raw strings so the form validation reports them
      // instead of silently dropping the model's configuration.
      params[model] = value
    }
  }
  if (Object.keys(params).length === 0) return ''
  return JSON.stringify(params, null, 2)
}
