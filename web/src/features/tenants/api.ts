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
import { api } from '@/lib/api'

import type {
  ApiResponse,
  GetOrganizationsParams,
  GetProjectsParams,
  GetTeamsParams,
  GetTeamTokensParams,
  Organization,
  OrganizationInvitation,
  OrganizationInvitationPayload,
  OrganizationMember,
  OrganizationMemberPayload,
  OrganizationMemberResponse,
  OrganizationPayload,
  PageData,
  PaginationParams,
  Project,
  ProjectMember,
  ProjectMemberPayload,
  ProjectMemberResponse,
  ProjectPayload,
  TeamMember,
  TeamMemberPayload,
  TeamMemberResponse,
  TeamPayload,
  TeamResponse,
  TeamToken,
  TenantQuotaAccountType,
  TenantQuotaAllocatePayload,
  TenantQuotaMutationResult,
  TenantQuotaReclaimPayload,
  TenantQuotaSummary,
  TenantQuotaTopupPayload,
  TenantUserBrief,
} from './types'

function buildCandidateQuery(keyword: string, excludeMembers: boolean): string {
  const query = new URLSearchParams()
  const trimmed = keyword.trim()
  if (trimmed) query.set('keyword', trimmed)
  if (excludeMembers) query.set('exclude_members', 'true')
  const encoded = query.toString()
  return encoded ? `?${encoded}` : ''
}

function buildListQuery(params: {
  p?: number
  page_size?: number
  keyword?: string
  organization_id?: number
  team_id?: number
  project_id?: number
}): string {
  const query = new URLSearchParams()
  query.set('p', String(params.p ?? 1))
  query.set('page_size', String(params.page_size ?? 20))
  const keyword = params.keyword?.trim()
  if (keyword) query.set('keyword', keyword)
  if (params.organization_id && params.organization_id > 0) {
    query.set('organization_id', String(params.organization_id))
  }
  if (params.team_id && params.team_id > 0) {
    query.set('team_id', String(params.team_id))
  }
  if (params.project_id && params.project_id > 0) {
    query.set('project_id', String(params.project_id))
  }
  return query.toString()
}

// ============================================================================
// Organizations
// ============================================================================

export async function getOrganizations(
  params: GetOrganizationsParams = {}
): Promise<ApiResponse<PageData<Organization>>> {
  const res = await api.get(`/api/organization/?${buildListQuery(params)}`)
  return res.data
}

export async function getOrganization(
  id: number
): Promise<ApiResponse<Organization>> {
  const res = await api.get(`/api/organization/${id}`)
  return res.data
}

export async function createOrganization(
  data: OrganizationPayload
): Promise<ApiResponse<Organization>> {
  const res = await api.post('/api/organization/', data)
  return res.data
}

export async function updateOrganization(
  id: number,
  data: OrganizationPayload
): Promise<ApiResponse<Organization>> {
  const res = await api.put(`/api/organization/${id}`, data)
  return res.data
}

export async function deleteOrganization(id: number): Promise<ApiResponse> {
  const res = await api.delete(`/api/organization/${id}`)
  return res.data
}

export async function getOrganizationMembers(
  id: number
): Promise<ApiResponse<OrganizationMemberResponse[]>> {
  const res = await api.get(`/api/organization/${id}/members`)
  return res.data
}

export async function addOrganizationMember(
  id: number,
  data: OrganizationMemberPayload
): Promise<ApiResponse<OrganizationMember>> {
  const res = await api.post(`/api/organization/${id}/members`, data)
  return res.data
}

export async function updateOrganizationMember(
  id: number,
  userId: number,
  data: OrganizationMemberPayload
): Promise<ApiResponse<OrganizationMember>> {
  const res = await api.put(`/api/organization/${id}/members/${userId}`, data)
  return res.data
}

export async function deleteOrganizationMember(
  id: number,
  userId: number
): Promise<ApiResponse> {
  const res = await api.delete(`/api/organization/${id}/members/${userId}`)
  return res.data
}

// searchOrganizationUserCandidates 搜索可供添加为组织成员的启用用户。
// excludeMembers 为 true 时排除组织中已有的成员。
export async function searchOrganizationUserCandidates(
  id: number,
  keyword = '',
  excludeMembers = false
): Promise<ApiResponse<TenantUserBrief[]>> {
  const res = await api.get(
    `/api/organization/${id}/user-candidates${buildCandidateQuery(keyword, excludeMembers)}`
  )
  return res.data
}

export async function getOrganizationTokens(
  id: number,
  params: PaginationParams = {}
): Promise<ApiResponse<PageData<TeamToken>>> {
  const res = await api.get(
    `/api/organization/${id}/tokens?${buildListQuery(params)}`
  )
  return res.data
}

export async function getOrganizationInvitations(
  id: number
): Promise<ApiResponse<OrganizationInvitation[]>> {
  const res = await api.get(`/api/organization/${id}/invitations`)
  return res.data
}

export async function createOrganizationInvitation(
  id: number,
  data: OrganizationInvitationPayload
): Promise<ApiResponse<OrganizationInvitation>> {
  const res = await api.post(`/api/organization/${id}/invitations`, data)
  return res.data
}

export async function revokeOrganizationInvitation(
  id: number,
  invitationId: number
): Promise<ApiResponse<OrganizationInvitation>> {
  const res = await api.delete(
    `/api/organization/${id}/invitations/${invitationId}`
  )
  return res.data
}

// ============================================================================
// Tenant quota
// ============================================================================

function buildQuotaBasePath(id: number, targetType: TenantQuotaAccountType) {
  return `/api/${targetType}/${id}/quota`
}

export async function getTenantQuotaGrants(
  targetType: TenantQuotaAccountType,
  id: number
): Promise<ApiResponse<TenantQuotaSummary>> {
  const res = await api.get(`${buildQuotaBasePath(id, targetType)}/grants`)
  return res.data
}

export async function topupTenantQuota(
  targetType: Exclude<TenantQuotaAccountType, 'project'>,
  id: number,
  data: TenantQuotaTopupPayload
): Promise<ApiResponse<TenantQuotaMutationResult>> {
  const res = await api.post(
    `${buildQuotaBasePath(id, targetType)}/topup`,
    data
  )
  return res.data
}

export async function allocateTenantQuota(
  targetType: TenantQuotaAccountType,
  id: number,
  data: TenantQuotaAllocatePayload
): Promise<ApiResponse<TenantQuotaMutationResult>> {
  const res = await api.post(
    `${buildQuotaBasePath(id, targetType)}/allocate`,
    data
  )
  return res.data
}

export async function reclaimTenantQuota(
  targetType: TenantQuotaAccountType,
  id: number,
  data: TenantQuotaReclaimPayload
): Promise<ApiResponse<TenantQuotaMutationResult>> {
  const res = await api.post(
    `${buildQuotaBasePath(id, targetType)}/reclaim`,
    data
  )
  return res.data
}

// ============================================================================
// Teams
// ============================================================================

export async function getTeams(
  params: GetTeamsParams = {}
): Promise<ApiResponse<PageData<TeamResponse>>> {
  const res = await api.get(`/api/team/?${buildListQuery(params)}`)
  return res.data
}

export async function getTeam(id: number): Promise<ApiResponse<TeamResponse>> {
  const res = await api.get(`/api/team/${id}`)
  return res.data
}

export async function createTeam(
  data: TeamPayload
): Promise<ApiResponse<TeamResponse>> {
  const res = await api.post('/api/team/', data)
  return res.data
}

export async function updateTeam(
  id: number,
  data: TeamPayload
): Promise<ApiResponse<TeamResponse>> {
  const res = await api.put(`/api/team/${id}`, data)
  return res.data
}

export async function deleteTeam(id: number): Promise<ApiResponse> {
  const res = await api.delete(`/api/team/${id}`)
  return res.data
}

export async function transferTeamOwner(
  id: number,
  userId: number
): Promise<ApiResponse<TeamResponse>> {
  const res = await api.post(`/api/team/${id}/owner`, { user_id: userId })
  return res.data
}

export async function getTeamMembers(
  id: number
): Promise<ApiResponse<TeamMemberResponse[]>> {
  const res = await api.get(`/api/team/${id}/members`)
  return res.data
}

export async function addTeamMember(
  id: number,
  data: TeamMemberPayload
): Promise<ApiResponse<TeamMember>> {
  const res = await api.post(`/api/team/${id}/members`, data)
  return res.data
}

export async function updateTeamMember(
  id: number,
  userId: number,
  data: TeamMemberPayload
): Promise<ApiResponse<TeamMember>> {
  const res = await api.put(`/api/team/${id}/members/${userId}`, data)
  return res.data
}

export async function deleteTeamMember(
  id: number,
  userId: number
): Promise<ApiResponse<{ removed_tokens: number }>> {
  const res = await api.delete(`/api/team/${id}/members/${userId}`)
  return res.data
}

// searchTeamUserCandidates 搜索可供添加为团队成员的启用用户。
// excludeMembers 为 true 时排除团队中已有的成员。
export async function searchTeamUserCandidates(
  id: number,
  keyword = '',
  excludeMembers = false
): Promise<ApiResponse<TenantUserBrief[]>> {
  const res = await api.get(
    `/api/team/${id}/user-candidates${buildCandidateQuery(keyword, excludeMembers)}`
  )
  return res.data
}

export async function getTeamTokens(
  id: number,
  params: GetTeamTokensParams = {}
): Promise<ApiResponse<PageData<TeamToken>>> {
  const res = await api.get(`/api/team/${id}/tokens?${buildListQuery(params)}`)
  return res.data
}

// ============================================================================
// Projects
// ============================================================================

export async function getProjects(
  params: GetProjectsParams = {}
): Promise<ApiResponse<PageData<Project>>> {
  const res = await api.get(`/api/project/?${buildListQuery(params)}`)
  return res.data
}

export async function getProject(id: number): Promise<ApiResponse<Project>> {
  const res = await api.get(`/api/project/${id}`)
  return res.data
}

export async function createProject(
  data: ProjectPayload
): Promise<ApiResponse<Project>> {
  const res = await api.post('/api/project/', data)
  return res.data
}

export async function updateProject(
  id: number,
  data: ProjectPayload
): Promise<ApiResponse<Project>> {
  const res = await api.put(`/api/project/${id}`, data)
  return res.data
}

export async function deleteProject(id: number): Promise<ApiResponse> {
  const res = await api.delete(`/api/project/${id}`)
  return res.data
}

export async function transferProjectOwner(
  id: number,
  userId: number
): Promise<ApiResponse<Project>> {
  const res = await api.post(`/api/project/${id}/owner`, { user_id: userId })
  return res.data
}

// searchProjectUserCandidates 搜索可供添加为项目成员的启用用户。
// excludeMembers 为 true 时排除项目中已有的成员。
export async function searchProjectUserCandidates(
  id: number,
  keyword = '',
  excludeMembers = false
): Promise<ApiResponse<TenantUserBrief[]>> {
  const res = await api.get(
    `/api/project/${id}/user-candidates${buildCandidateQuery(keyword, excludeMembers)}`
  )
  return res.data
}

export async function getProjectMembers(
  id: number
): Promise<ApiResponse<ProjectMemberResponse[]>> {
  const res = await api.get(`/api/project/${id}/members`)
  return res.data
}

export async function addProjectMember(
  id: number,
  data: ProjectMemberPayload
): Promise<ApiResponse<ProjectMember>> {
  const res = await api.post(`/api/project/${id}/members`, data)
  return res.data
}

export async function updateProjectMember(
  id: number,
  userId: number,
  data: ProjectMemberPayload
): Promise<ApiResponse<ProjectMember>> {
  const res = await api.put(`/api/project/${id}/members/${userId}`, data)
  return res.data
}

export async function deleteProjectMember(
  id: number,
  userId: number
): Promise<ApiResponse> {
  const res = await api.delete(`/api/project/${id}/members/${userId}`)
  return res.data
}
