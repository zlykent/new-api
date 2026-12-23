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
import type { TenantUserBrief } from '../types'

export function getTenantDisplayName(entity: {
  display_name?: string
  name: string
}) {
  const displayName = entity.display_name?.trim()
  return displayName || entity.name
}

// getTenantUserLabel 返回成员或候选用户的展示名，缺少用户信息时回退为用户 ID。
export function getTenantUserLabel(
  user?: TenantUserBrief | null,
  fallbackId?: number
): string {
  const label = user?.display_name?.trim() || user?.username?.trim()
  if (label) return label
  const id = user?.id ?? fallbackId
  return id ? `#${id}` : ''
}
