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
import type { TFunction } from 'i18next'

export const TENANT_STATUS = {
  ENABLED: 1,
  BLOCKED: 0,
} as const

export const TENANT_STATUS_CONFIG: Record<
  number,
  { label: string; variant: 'success' | 'danger'; value: number }
> = {
  [TENANT_STATUS.ENABLED]: {
    label: 'Enabled',
    variant: 'success',
    value: TENANT_STATUS.ENABLED,
  },
  [TENANT_STATUS.BLOCKED]: {
    label: 'Blocked',
    variant: 'danger',
    value: TENANT_STATUS.BLOCKED,
  },
}

export const ORGANIZATION_ROLE = {
  ADMIN: 'org_admin',
  MEMBER: 'member',
} as const

export const TEAM_ROLE = {
  ADMIN: 'admin',
  USER: 'user',
} as const

export const PROJECT_ROLE = {
  ADMIN: 'admin',
  MEMBER: 'member',
} as const

// TENANT_ROLE 为后端返回的当前用户在团队/项目上的跨层级角色。
export const TENANT_ROLE = {
  ORGANIZATION_ADMIN: 'organization_admin',
  TEAM_OWNER: 'team_owner',
  TEAM_ADMIN: 'team_admin',
  PROJECT_OWNER: 'project_owner',
  PROJECT_ADMIN: 'project_admin',
} as const

export function getOrganizationRoleLabel(role: string, t: TFunction): string {
  if (role === ORGANIZATION_ROLE.ADMIN) return t('Organization admin')
  if (role === ORGANIZATION_ROLE.MEMBER) return t('Member')
  return role
}

export function getTeamRoleLabel(role: string, t: TFunction): string {
  if (role === TEAM_ROLE.ADMIN) return t('Team admin')
  if (role === TEAM_ROLE.USER) return t('Member')
  return role
}

export function getProjectRoleLabel(role: string, t: TFunction): string {
  if (role === PROJECT_ROLE.ADMIN) return t('Project admin')
  if (role === PROJECT_ROLE.MEMBER) return t('Member')
  return role
}

export function getOrganizationRoleOptions(t: TFunction) {
  return [
    { label: t('Organization admin'), value: ORGANIZATION_ROLE.ADMIN },
    { label: t('Member'), value: ORGANIZATION_ROLE.MEMBER },
  ]
}

export function getTeamRoleOptions(t: TFunction) {
  return [
    { label: t('Team admin'), value: TEAM_ROLE.ADMIN },
    { label: t('Member'), value: TEAM_ROLE.USER },
  ]
}

export function getProjectRoleOptions(t: TFunction) {
  return [
    { label: t('Project admin'), value: PROJECT_ROLE.ADMIN },
    { label: t('Member'), value: PROJECT_ROLE.MEMBER },
  ]
}

export const TENANT_ERROR_MESSAGES = {
  ORGANIZATIONS_LOAD_FAILED: 'Failed to load organizations',
  ORGANIZATION_LOAD_FAILED: 'Failed to load organization',
  ORGANIZATION_CREATE_FAILED: 'Failed to create organization',
  ORGANIZATION_UPDATE_FAILED: 'Failed to update organization',
  ORGANIZATION_DELETE_FAILED: 'Failed to delete organization',
  ORGANIZATION_MEMBERS_LOAD_FAILED: 'Failed to load organization members',
  ORGANIZATION_MEMBER_ADD_FAILED: 'Failed to add organization member',
  ORGANIZATION_MEMBER_UPDATE_FAILED: 'Failed to update organization member',
  ORGANIZATION_MEMBER_REMOVE_FAILED: 'Failed to remove organization member',
  TEAMS_LOAD_FAILED: 'Failed to load teams',
  TEAM_LOAD_FAILED: 'Failed to load team',
  TEAM_CREATE_FAILED: 'Failed to create team',
  TEAM_UPDATE_FAILED: 'Failed to update team',
  TEAM_DELETE_FAILED: 'Failed to delete team',
  TEAM_MEMBERS_LOAD_FAILED: 'Failed to load team members',
  TEAM_MEMBER_ADD_FAILED: 'Failed to add team member',
  TEAM_MEMBER_UPDATE_FAILED: 'Failed to update team member',
  TEAM_MEMBER_REMOVE_FAILED: 'Failed to remove team member',
  TEAM_OWNER_TRANSFER_FAILED: 'Failed to transfer team owner',
  TEAM_TOKENS_LOAD_FAILED: 'Failed to load team API keys',
  ORGANIZATION_TOKENS_LOAD_FAILED: 'Failed to load organization API keys',
  INVITATIONS_LOAD_FAILED: 'Failed to load invitation links',
  INVITATION_CREATE_FAILED: 'Failed to create invitation link',
  INVITATION_REVOKE_FAILED: 'Failed to revoke invitation link',
  QUOTA_LOAD_FAILED: 'Failed to load quota',
  QUOTA_TOPUP_FAILED: 'Failed to top up quota',
  QUOTA_ALLOCATE_FAILED: 'Failed to allocate quota',
  QUOTA_RECLAIM_FAILED: 'Failed to reclaim quota',
  PROJECTS_LOAD_FAILED: 'Failed to load projects',
  PROJECT_LOAD_FAILED: 'Failed to load project',
  PROJECT_CREATE_FAILED: 'Failed to create project',
  PROJECT_UPDATE_FAILED: 'Failed to update project',
  PROJECT_DELETE_FAILED: 'Failed to delete project',
  PROJECT_OWNER_TRANSFER_FAILED: 'Failed to transfer project owner',
  PROJECT_MEMBERS_LOAD_FAILED: 'Failed to load project members',
  PROJECT_MEMBER_ADD_FAILED: 'Failed to add project member',
  PROJECT_MEMBER_UPDATE_FAILED: 'Failed to update project member',
  PROJECT_MEMBER_REMOVE_FAILED: 'Failed to remove project member',
  OPTIONS_LOAD_FAILED: 'Failed to load options',
  UNEXPECTED: 'An unexpected error occurred',
} as const

export const TENANT_SUCCESS_MESSAGES = {
  ORGANIZATION_CREATED: 'Organization created successfully',
  ORGANIZATION_UPDATED: 'Organization updated successfully',
  ORGANIZATION_DELETED: 'Organization deleted successfully',
  ORGANIZATION_MEMBER_ADDED: 'Organization member added successfully',
  ORGANIZATION_MEMBER_UPDATED: 'Organization member updated successfully',
  ORGANIZATION_MEMBER_REMOVED: 'Organization member removed successfully',
  INVITATION_CREATED: 'Invitation link created successfully',
  INVITATION_REVOKED: 'Invitation link revoked successfully',
  TEAM_CREATED: 'Team created successfully',
  TEAM_UPDATED: 'Team updated successfully',
  TEAM_DELETED: 'Team deleted successfully',
  TEAM_MEMBER_ADDED: 'Team member added successfully',
  TEAM_MEMBER_UPDATED: 'Team member updated successfully',
  TEAM_MEMBER_REMOVED: 'Team member removed successfully',
  TEAM_OWNER_TRANSFERRED: 'Team ownership transferred successfully',
  PROJECT_CREATED: 'Project created successfully',
  PROJECT_UPDATED: 'Project updated successfully',
  PROJECT_DELETED: 'Project deleted successfully',
  PROJECT_OWNER_TRANSFERRED: 'Project ownership transferred successfully',
  PROJECT_MEMBER_ADDED: 'Project member added successfully',
  PROJECT_MEMBER_UPDATED: 'Project member updated successfully',
  PROJECT_MEMBER_REMOVED: 'Project member removed successfully',
  TOKEN_DELETED: 'API key deleted successfully',
  QUOTA_TOPPED_UP: 'Quota topped up successfully',
  QUOTA_ALLOCATED: 'Quota allocated successfully',
  QUOTA_RECLAIMED: 'Quota reclaimed successfully',
  KEY_COPIED: 'Copied to clipboard',
} as const
