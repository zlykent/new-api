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
import type {
  OrganizationInvitation,
  OrganizationInvitationPayload,
} from '../types'

export const MAX_ORGANIZATION_INVITATION_USES = 100000
export const MAX_ORGANIZATION_INVITATION_EXPIRY_MINUTES = 10 * 365 * 24 * 60

export type OrganizationInvitationUsageMode =
  | 'one_time'
  | 'limited'
  | 'unlimited'

export type OrganizationInvitationExpiryMode =
  | 'minutes'
  | 'hours'
  | 'days'
  | 'permanent'

export type OrganizationInvitationStatus =
  | 'active'
  | 'revoked'
  | 'expired'
  | 'exhausted'

export const INVITATION_EXPIRY_UNIT_MINUTES: Record<
  Exclude<OrganizationInvitationExpiryMode, 'permanent'>,
  number
> = {
  minutes: 1,
  hours: 60,
  days: 24 * 60,
}

export function getInvitationExpiryMaxValue(
  mode: OrganizationInvitationExpiryMode
): number {
  if (mode === 'permanent') return 0
  return Math.floor(
    MAX_ORGANIZATION_INVITATION_EXPIRY_MINUTES /
      INVITATION_EXPIRY_UNIT_MINUTES[mode]
  )
}

export function buildOrganizationInvitationPayload(params: {
  usageMode: OrganizationInvitationUsageMode
  maxUses: number
  expiryMode: OrganizationInvitationExpiryMode
  expiryValue: number
}): OrganizationInvitationPayload | null {
  let maxUses = 0
  if (params.usageMode === 'one_time') {
    maxUses = 1
  } else if (params.usageMode === 'limited') {
    if (
      !Number.isInteger(params.maxUses) ||
      params.maxUses < 1 ||
      params.maxUses > MAX_ORGANIZATION_INVITATION_USES
    ) {
      return null
    }
    maxUses = params.maxUses
  }

  if (params.expiryMode === 'permanent') {
    return { max_uses: maxUses, expires_in_minutes: 0 }
  }

  const unitMinutes = INVITATION_EXPIRY_UNIT_MINUTES[params.expiryMode]
  if (!Number.isInteger(params.expiryValue) || params.expiryValue < 1) {
    return null
  }
  const expiresInMinutes = params.expiryValue * unitMinutes
  if (expiresInMinutes > MAX_ORGANIZATION_INVITATION_EXPIRY_MINUTES) {
    return null
  }
  return { max_uses: maxUses, expires_in_minutes: expiresInMinutes }
}

export function getOrganizationInvitationStatus(
  invitation: Pick<
    OrganizationInvitation,
    'revoked_at' | 'expires_at' | 'max_uses' | 'used_count'
  >,
  nowSeconds = Math.floor(Date.now() / 1000)
): OrganizationInvitationStatus {
  if (invitation.revoked_at > 0) return 'revoked'
  if (invitation.expires_at > 0 && nowSeconds >= invitation.expires_at) {
    return 'expired'
  }
  if (invitation.max_uses > 0 && invitation.used_count >= invitation.max_uses) {
    return 'exhausted'
  }
  return 'active'
}

export function getOrganizationInvitationLink(token: string): string {
  const origin = typeof window === 'undefined' ? '' : window.location.origin
  return `${origin}/sign-up?invite=${encodeURIComponent(token)}`
}
