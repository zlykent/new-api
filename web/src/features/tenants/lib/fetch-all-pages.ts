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
import type { ApiResponse, PageData } from '../types'

// 后端单页上限为 100，选项类接口需要逐页拉取以覆盖超过一页的资源。
const MAX_PAGES = 50

export async function fetchAllPages<T>(
  fetchPage: (page: number) => Promise<ApiResponse<PageData<T>>>
): Promise<ApiResponse<PageData<T>>> {
  const first = await fetchPage(1)
  const firstData = first.data
  if (!first.success || !firstData) return first

  const items: T[] = Array.isArray(firstData.items) ? [...firstData.items] : []
  const total =
    typeof firstData.total === 'number' && Number.isFinite(firstData.total)
      ? firstData.total
      : items.length

  let page = 1
  while (items.length < total && page < MAX_PAGES) {
    page += 1
    const next = await fetchPage(page)
    if (!next.success || !next.data) return next
    const pageItems = Array.isArray(next.data.items) ? next.data.items : []
    if (pageItems.length === 0) break
    items.push(...pageItems)
  }

  return {
    ...first,
    data: {
      ...firstData,
      items,
      total: Math.max(total, items.length),
    },
  }
}
