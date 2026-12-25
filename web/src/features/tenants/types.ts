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
export type JSONObject = Record<string, unknown>
export type ModelLimitMap = Record<string, number>

export type OrganizationRole = 'org_admin' | 'member'
export type TeamRole = 'admin' | 'user'
export type ProjectRole = 'admin' | 'member'

// 资源归属范围：公共、组织、团队、项目
export type ResourceScopeType = 'public' | 'organization' | 'team' | 'project'

export interface ResourceScope {
  owner_scope?: ResourceScopeType | string
  owner_id?: number
}

export interface ApiResponse<T = unknown> {
  success: boolean
  message?: string
  message_key?: string
  message_params?: Record<string, unknown>
  data?: T
}

export interface PageData<T> {
  page: number
  page_size: number
  total: number
  items: T[]
}

export interface TenantPolicy {
  status: number
  models: string[]
  max_budget: number
  budget_duration: string
  spend: number
  budget_reset_at: number
  rpm_limit: number
  tpm_limit: number
  model_rpm_limits: ModelLimitMap
  model_tpm_limits: ModelLimitMap
  custom_params: JSONObject
  model_custom_params: JSONObject
  own_model_custom_params: JSONObject
  remark: string
}

export interface TenantUserBrief {
  id: number
  username: string
  display_name: string
  email: string
}

export interface Organization extends TenantPolicy {
  id: number
  name: string
  display_name: string
  quota?: number
  quota_out?: number
  created_by: number
  created_at: number
  updated_at: number
  // my_role 为当前用户在该组织中的成员角色，用于判断组织管理员权限
  my_role?: OrganizationRole | string
}

export interface OrganizationMember {
  id: number
  organization_id: number
  user_id: number
  role: OrganizationRole | string
  quota?: number
  quota_out?: number
  max_budget?: number
  spend?: number
  created_at: number
}

export interface OrganizationMemberResponse extends OrganizationMember {
  user?: TenantUserBrief
}

export interface OrganizationInvitation {
  id: number
  organization_id: number
  token: string
  max_uses: number
  used_count: number
  expires_at: number
  revoked_at: number
  created_by: number
  created_at: number
  updated_at: number
}

export interface OrganizationInvitationPayload {
  max_uses: number
  expires_in_minutes: number
}

export interface Team extends TenantPolicy {
  id: number
  organization_id: number
  name: string
  display_name: string
  quota?: number
  quota_out?: number
  owner_id?: number
  owner?: TenantUserBrief
  team_member_budget: number
  created_by: number
  created_at: number
  updated_at: number
  // my_role 为当前用户在该团队上的管理角色，用于前端权限门控
  my_role?: string
}

export interface TeamResponse extends Team {
  organization_name?: string
}

export interface TeamMember {
  id: number
  team_id: number
  user_id: number
  role: TeamRole | string
  quota?: number
  quota_out?: number
  max_budget_in_team: number
  spend: number
  created_at: number
}

export interface TeamMemberResponse extends TeamMember {
  user?: TenantUserBrief
}

export interface Project extends TenantPolicy {
  id: number
  team_id: number
  name: string
  display_name: string
  quota?: number
  quota_out?: number
  owner_id?: number
  owner?: TenantUserBrief
  created_by: number
  created_at: number
  updated_at: number
  // my_role 为当前用户在该项目上的管理角色，用于前端权限门控
  my_role?: string
}

export interface ProjectMember {
  id: number
  project_id: number
  user_id: number
  role: ProjectRole | string
  quota?: number
  quota_out?: number
  max_budget: number
  spend: number
  created_at: number
}

export interface ProjectMemberResponse extends ProjectMember {
  user?: TenantUserBrief
}

export interface TeamToken {
  id: number
  user_id: number
  name: string
  key: string
  status: number
  organization_id?: number
  team_id: number
  project_id: number
  is_service_account: boolean
  auto_groups?: string[] | null
  allow_user_quota_query?: boolean
  remain_quota: number
  used_quota: number
  unlimited_quota: boolean
  expired_time: number
  created_time: number
  accessed_time?: number
  group?: string
  model_limits_enabled?: boolean
  model_limits?: string
  allow_ips?: string | null
  cross_group_retry?: boolean
}

export interface PaginationParams {
  p?: number
  page_size?: number
}

export interface GetOrganizationsParams extends PaginationParams {
  keyword?: string
}

export interface GetTeamsParams extends PaginationParams {
  keyword?: string
  organization_id?: number
}

export interface GetProjectsParams extends PaginationParams {
  keyword?: string
  team_id?: number
}

export interface GetTeamTokensParams extends PaginationParams {
  project_id?: number
}

export type TenantQuotaAccountType = 'organization' | 'team' | 'project'

export type TenantQuotaTargetType =
  | 'organization'
  | 'organization_member'
  | 'team'
  | 'team_member'
  | 'project'
  | 'project_member'

export interface TenantQuotaGrant {
  id: number
  kind: 'topup' | 'allocation' | 'reclaim' | string
  source_type: string
  source_id: number
  target_type: TenantQuotaTargetType | string
  target_id: number
  amount: number
  created_by: number
  created_at: number
  remark: string
}

export interface TenantQuotaAllocatedTarget {
  target_type: TenantQuotaTargetType | string
  target_id: number
  allocated: number
  reclaimed: number
  net: number
  grants: TenantQuotaGrant[]
}

export interface TenantQuotaSummary {
  target_type: TenantQuotaAccountType | string
  target_id: number
  max_budget: number
  unlimited: boolean
  total_quota: number
  quota: number
  quota_out: number
  grants: TenantQuotaGrant[]
  allocated_targets: TenantQuotaAllocatedTarget[]
}

export interface TenantQuotaMutationResult {
  grant: TenantQuotaGrant
  quota: number
  quota_out: number
}

export interface TenantQuotaTopupPayload {
  amount: number
  remark?: string
}

export interface TenantQuotaAllocatePayload {
  target_type: string
  target_id: number
  amount: number
  remark?: string
}

export interface TenantQuotaReclaimPayload {
  target_type: string
  target_id: number
  amount: number
  remark?: string
}

export interface TenantPolicyPayload {
  status?: number
  models?: string[]
  max_budget?: number
  budget_duration?: string
  rpm_limit?: number
  tpm_limit?: number
  model_rpm_limits?: ModelLimitMap
  model_tpm_limits?: ModelLimitMap
  custom_params?: JSONObject
  model_custom_params?: JSONObject
  own_model_custom_params?: JSONObject
  remark?: string
}

export interface OrganizationPayload extends TenantPolicyPayload {
  name?: string
  display_name?: string
}

export interface TeamPayload extends TenantPolicyPayload {
  name?: string
  display_name?: string
  organization_id?: number
  team_member_budget?: number
}

export interface ProjectPayload extends TenantPolicyPayload {
  name?: string
  display_name?: string
  team_id?: number
}

export interface OrganizationMemberPayload {
  user_id?: number
  role: OrganizationRole | string
  max_budget?: number
}

export interface TeamMemberPayload {
  user_id?: number
  role: TeamRole | string
  max_budget_in_team?: number
}

export interface ProjectMemberPayload {
  user_id?: number
  role: ProjectRole | string
  max_budget?: number
}
