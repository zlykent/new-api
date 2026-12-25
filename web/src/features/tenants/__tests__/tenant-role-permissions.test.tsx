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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
} from '@tanstack/react-router'
import {
  render,
  renderHook,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { TooltipProvider } from '@/components/ui/tooltip'
import { ROLE } from '@/lib/roles'
import { Route as OrganizationsRoute } from '@/routes/_authenticated/organizations/index'
import { useAuthStore, type AuthUser } from '@/stores/auth-store'

import {
  createTeam,
  getOrganizationMembers,
  getOrganizations,
  getProjectMembers,
  getTeamMembers,
  updateTeam,
} from '../api'
import { useOrganizationColumns } from '../components/organizations-columns'
import { Organizations } from '../components/organizations-page'
import { ProjectMembersDialog } from '../components/project-members-dialog'
import { useProjectColumns } from '../components/projects-columns'
import { TeamMembersDialog } from '../components/team-members-dialog'
import { TeamMutateDrawer } from '../components/team-mutate-drawer'
import { useTeamColumns } from '../components/teams-columns'
import type {
  Organization,
  OrganizationMemberResponse,
  Project,
  ProjectMemberResponse,
  TeamMemberResponse,
  TeamResponse,
} from '../types'

vi.mock('../api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../api')>()
  return {
    ...actual,
    addOrganizationMember: vi.fn(),
    createOrganization: vi.fn(),
    createTeam: vi.fn(),
    deleteOrganization: vi.fn(),
    deleteOrganizationMember: vi.fn(),
    getOrganizationMembers: vi.fn(),
    getOrganizations: vi.fn(),
    getProjectMembers: vi.fn(),
    getTeamMembers: vi.fn(),
    searchOrganizationUserCandidates: vi.fn(),
    updateOrganization: vi.fn(),
    updateOrganizationMember: vi.fn(),
    updateTeam: vi.fn(),
  }
})

vi.mock('@/lib/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/api')>()
  return {
    ...actual,
    getUserModels: vi.fn().mockResolvedValue({ success: true, data: [] }),
  }
})

function ok<T>(data: T) {
  return { success: true, message: '', data }
}

function organizationPage(items: Organization[]) {
  return { items, total: items.length, page: 1, page_size: 100 }
}

const basePolicy = {
  status: 1,
  models: [],
  max_budget: -1,
  budget_duration: '',
  spend: 0,
  budget_reset_at: 0,
  rpm_limit: 0,
  tpm_limit: 0,
  model_rpm_limits: {},
  model_tpm_limits: {},
  custom_params: {},
  model_custom_params: {},
  own_model_custom_params: {},
  remark: '',
}

function makeOrganization(overrides: Partial<Organization> = {}): Organization {
  return {
    ...basePolicy,
    id: 1,
    name: 'acme',
    display_name: 'Acme',
    created_by: 1,
    created_at: 1,
    updated_at: 1,
    ...overrides,
  }
}

function makeOrganizationMember(
  overrides: Partial<OrganizationMemberResponse> = {}
): OrganizationMemberResponse {
  return {
    id: 1,
    organization_id: 1,
    user_id: 9,
    role: 'org_admin',
    max_budget: -1,
    spend: 0,
    created_at: 1,
    ...overrides,
  }
}

function makeTeamResponse(overrides: Partial<TeamResponse> = {}): TeamResponse {
  return {
    ...basePolicy,
    id: 21,
    organization_id: 31,
    name: 'alpha',
    display_name: 'Alpha',
    team_member_budget: -1,
    created_by: 9,
    created_at: 1,
    updated_at: 1,
    my_role: 'team_owner',
    ...overrides,
  }
}

function makeTeamMember(
  overrides: Partial<TeamMemberResponse> = {}
): TeamMemberResponse {
  return {
    id: 1,
    team_id: 21,
    user_id: 9,
    role: 'admin',
    max_budget_in_team: -1,
    spend: 0,
    created_at: 1,
    user: {
      id: 9,
      username: 'owner',
      display_name: 'Owner User',
      email: 'owner@example.com',
    },
    ...overrides,
  }
}

function makeProject(overrides: Partial<Project> = {}): Project {
  return {
    ...basePolicy,
    id: 41,
    team_id: 21,
    name: 'web',
    display_name: 'Web',
    owner_id: 9,
    model_rpm_limits: {},
    model_tpm_limits: {},
    created_by: 9,
    created_at: 1,
    updated_at: 1,
    my_role: 'project_owner',
    ...overrides,
  }
}

function makeProjectMember(
  overrides: Partial<ProjectMemberResponse> = {}
): ProjectMemberResponse {
  return {
    id: 1,
    project_id: 41,
    user_id: 9,
    role: 'admin',
    max_budget: -1,
    spend: 0,
    created_at: 1,
    user: {
      id: 9,
      username: 'owner',
      display_name: 'Owner User',
      email: 'owner@example.com',
    },
    ...overrides,
  }
}

function setAuthUser(role: number) {
  const user: AuthUser = { id: 9, username: 'tester', role }
  useAuthStore.getState().auth.setUser(user)
}

function renderOrganizationActions(
  organization: Organization,
  permissions: { isAdmin: boolean; isRoot?: boolean }
) {
  const { result } = renderHook(() =>
    useOrganizationColumns({
      isAdmin: permissions.isAdmin,
      isRoot: permissions.isRoot ?? false,
      onEdit: vi.fn(),
      onMembers: vi.fn(),
      onInvitations: vi.fn(),
      onTokens: vi.fn(),
      onQuota: vi.fn(),
      onDelete: vi.fn(),
    })
  )
  const actionsColumn = result.current.find((column) => column.id === 'actions')
  const renderCell = actionsColumn?.cell as unknown as (context: {
    row: { original: Organization }
  }) => ReactNode
  return render(
    <TooltipProvider>
      {renderCell({ row: { original: organization } })}
    </TooltipProvider>
  )
}

function renderTeamActions(team: TeamResponse) {
  const { result } = renderHook(() =>
    useTeamColumns({
      onEdit: vi.fn(),
      onMembers: vi.fn(),
      onTokens: vi.fn(),
      onQuota: vi.fn(),
      onTransferOwner: vi.fn(),
      onDelete: vi.fn(),
    })
  )
  const actionsColumn = result.current.find((column) => column.id === 'actions')
  const renderCell = actionsColumn?.cell as unknown as (context: {
    row: { original: TeamResponse }
  }) => ReactNode
  return render(
    <TooltipProvider>{renderCell({ row: { original: team } })}</TooltipProvider>
  )
}

function renderProjectActions(project: Project) {
  const { result } = renderHook(() =>
    useProjectColumns({
      teamNames: new Map(),
      onEdit: vi.fn(),
      onMembers: vi.fn(),
      onQuota: vi.fn(),
      onTransferOwner: vi.fn(),
      onDelete: vi.fn(),
    })
  )
  const actionsColumn = result.current.find((column) => column.id === 'actions')
  const renderCell = actionsColumn?.cell as unknown as (context: {
    row: { original: Project }
  }) => ReactNode
  return render(
    <TooltipProvider>
      {renderCell({ row: { original: project } })}
    </TooltipProvider>
  )
}

function renderTeamDrawer() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={queryClient}>
      <TeamMutateDrawer open onOpenChange={vi.fn()} />
    </QueryClientProvider>
  )
}

function renderWithQueryClient(node: ReactNode) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={queryClient}>{node}</QueryClientProvider>
  )
}

async function organizationRoutePath(user: AuthUser) {
  useAuthStore.getState().auth.setUser(user)
  const root = createRootRoute()
  const authenticated = createRoute({
    getParentRoute: () => root,
    id: '_authenticated',
  })
  const organizations = createRoute({
    getParentRoute: () => authenticated,
    path: '/organizations',
    beforeLoad: OrganizationsRoute.options.beforeLoad as () => void,
  })
  const forbidden = createRoute({
    getParentRoute: () => authenticated,
    path: '/403',
  })
  const router = createRouter({
    routeTree: root.addChildren([
      authenticated.addChildren([organizations, forbidden]),
    ]),
    history: createMemoryHistory({ initialEntries: ['/organizations'] }),
  })
  await router.load()
  return router.state.location.pathname
}

describe('tenant role permissions', () => {
  beforeEach(() => {
    vi.mocked(createTeam).mockReset()
    vi.mocked(getOrganizationMembers).mockReset()
    vi.mocked(getOrganizations).mockReset()
    vi.mocked(getProjectMembers).mockReset()
    vi.mocked(getTeamMembers).mockReset()
    vi.mocked(updateTeam).mockReset()
  })

  afterEach(() => {
    useAuthStore.getState().auth.setUser(null)
  })

  it('only root can manage organizations while other admins and org admins manage members', async () => {
    const user = userEvent.setup()

    const memberView = renderOrganizationActions(
      makeOrganization({ my_role: 'member' }),
      { isAdmin: false }
    )
    expect(
      screen.queryByRole('button', { name: 'Edit' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Open menu' })
    ).not.toBeInTheDocument()
    expect(screen.getByText('-')).toBeVisible()
    memberView.unmount()

    const orgAdminView = renderOrganizationActions(
      makeOrganization({ my_role: 'org_admin' }),
      { isAdmin: false }
    )
    expect(
      screen.queryByRole('button', { name: 'Edit' })
    ).not.toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Open menu' }))
    expect(await screen.findByText('Members')).toBeVisible()
    expect(screen.getByText('API Keys')).toBeVisible()
    expect(screen.getByText('Quota')).toBeVisible()
    expect(screen.queryByText('Delete')).not.toBeInTheDocument()
    orgAdminView.unmount()

    // 普通管理员（role 10）没有组织管理权限，只能管理成员。
    const adminView = renderOrganizationActions(makeOrganization(), {
      isAdmin: true,
    })
    expect(
      screen.queryByRole('button', { name: 'Edit' })
    ).not.toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Open menu' }))
    expect(await screen.findByText('Members')).toBeVisible()
    expect(screen.queryByText('Delete')).not.toBeInTheDocument()
    adminView.unmount()

    renderOrganizationActions(makeOrganization(), {
      isAdmin: true,
      isRoot: true,
    })
    expect(screen.getByRole('button', { name: 'Edit' })).toBeVisible()
    await user.click(screen.getByRole('button', { name: 'Open menu' }))
    expect(await screen.findByText('Members')).toBeVisible()
    expect(screen.getByText('Delete')).toBeVisible()
  })

  it('auto-assigns the only organization for non-admins without showing the organization selector', async () => {
    setAuthUser(ROLE.USER)
    const orgA = makeOrganization({
      id: 31,
      name: 'org-a',
      display_name: 'Org A',
    })
    vi.mocked(getOrganizations).mockResolvedValue(ok(organizationPage([orgA])))
    vi.mocked(createTeam).mockResolvedValue(
      ok(
        makeTeamResponse({
          organization_id: orgA.id,
          organization_name: 'Org A',
        })
      )
    )
    renderTeamDrawer()
    const user = userEvent.setup()

    await waitFor(() => expect(getOrganizations).toHaveBeenCalled())
    // 组织加载完成后，非管理员只属于一个组织时不再展示组织选择器。
    await waitFor(() =>
      expect(
        screen.queryByPlaceholderText('Search organizations...')
      ).not.toBeInTheDocument()
    )

    await user.type(screen.getByPlaceholderText('Enter team name'), 'Alpha')
    await user.click(screen.getByRole('button', { name: 'Save changes' }))
    await waitFor(() => expect(createTeam).toHaveBeenCalled())
    expect(vi.mocked(createTeam).mock.calls[0]?.[0]?.organization_id).toBe(
      orgA.id
    )
  })

  it('creates an organization-less team for non-admins without any organization', async () => {
    setAuthUser(ROLE.USER)
    vi.mocked(getOrganizations).mockResolvedValue(ok(organizationPage([])))
    vi.mocked(createTeam).mockResolvedValue(
      ok(makeTeamResponse({ organization_id: 0 }))
    )
    renderTeamDrawer()
    const user = userEvent.setup()

    await waitFor(() => expect(getOrganizations).toHaveBeenCalled())
    expect(
      screen.queryByPlaceholderText('Search organizations...')
    ).not.toBeInTheDocument()

    await user.type(screen.getByPlaceholderText('Enter team name'), 'Loose')
    await user.click(screen.getByRole('button', { name: 'Save changes' }))
    await waitFor(() => expect(createTeam).toHaveBeenCalled())
    expect(vi.mocked(createTeam).mock.calls[0]?.[0]?.organization_id).toBe(0)
  })

  it('shows member management directly to org admins instead of the organization list', async () => {
    vi.mocked(getOrganizationMembers).mockResolvedValue(
      ok([
        makeOrganizationMember({
          user: {
            id: 9,
            username: 'orgadmin',
            display_name: 'Org Admin',
            email: 'orgadmin@example.com',
          },
        }),
      ])
    )
    useAuthStore.getState().auth.setUser({
      id: 9,
      username: 'orgadmin',
      role: ROLE.USER,
      permissions: { tenant_manager: true },
      organization: {
        id: 1,
        name: 'acme',
        display_name: 'Acme',
        role: 'org_admin',
      },
    })
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })

    const view = render(
      <QueryClientProvider client={queryClient}>
        <Organizations />
      </QueryClientProvider>
    )

    expect(
      screen.getByRole('heading', { name: /Organization members/ })
    ).toBeVisible()
    expect(screen.getByText('Manage members of Acme.')).toBeVisible()
    expect(
      screen.queryByRole('heading', { name: 'Organizations' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Create Organization' })
    ).not.toBeInTheDocument()
    expect(await screen.findByText('Org Admin')).toBeVisible()
    expect(getOrganizationMembers).toHaveBeenCalledWith(1)
    expect(getOrganizations).not.toHaveBeenCalled()
    expect(
      screen.queryByRole('combobox', { name: 'User' })
    ).not.toBeInTheDocument()
    expect(screen.getByPlaceholderText('Search members...')).toBeVisible()
    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: 'Add member' }))
    const dialog = await screen.findByRole('dialog')
    expect(
      within(dialog).getByRole('heading', { name: 'Add member' })
    ).toBeVisible()
    // 先卸载组件再重置全局用户，避免组织管理列表在无路由上下文的环境中渲染。
    view.unmount()
  })

  it('filters the organization member list from the toolbar search', async () => {
    vi.mocked(getOrganizationMembers).mockResolvedValue(
      ok([
        makeOrganizationMember({
          user: {
            id: 9,
            username: 'orgadmin',
            display_name: 'Org Admin',
            email: 'orgadmin@example.com',
          },
        }),
        makeOrganizationMember({
          id: 2,
          user_id: 10,
          role: 'member',
          user: {
            id: 10,
            username: 'bob',
            display_name: 'Bob',
            email: 'bob@example.com',
          },
        }),
      ])
    )
    useAuthStore.getState().auth.setUser({
      id: 9,
      username: 'orgadmin',
      role: ROLE.USER,
      permissions: { tenant_manager: true },
      organization: {
        id: 1,
        name: 'acme',
        display_name: 'Acme',
        role: 'org_admin',
      },
    })
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    const view = render(
      <QueryClientProvider client={queryClient}>
        <Organizations />
      </QueryClientProvider>
    )
    expect(await screen.findByText('Org Admin')).toBeVisible()
    expect(screen.getByText('Bob')).toBeVisible()

    const user = userEvent.setup()
    const search = screen.getByPlaceholderText('Search members...')
    await user.type(search, 'bob')
    await waitFor(
      () => expect(screen.queryByText('Org Admin')).not.toBeInTheDocument(),
      { timeout: 2000 }
    )
    expect(screen.getByText('Bob')).toBeVisible()

    await user.clear(search)
    await user.type(search, 'zzz')
    expect(
      await screen.findByText('No members found', {}, { timeout: 2000 })
    ).toBeVisible()
    expect(screen.queryByText('Bob')).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Reset' }))
    expect(await screen.findByText('Org Admin')).toBeVisible()
    expect(screen.getByText('Bob')).toBeVisible()
    view.unmount()
  })

  it('blocks platform users from organization management while admins and org admins keep access', async () => {
    const member: AuthUser = {
      id: 9,
      username: 'member',
      role: ROLE.USER,
      organization: { id: 1, name: 'acme', role: 'member' },
    }
    expect(await organizationRoutePath(member)).toBe('/403')
    expect(
      await organizationRoutePath({ id: 9, username: 'plain', role: ROLE.USER })
    ).toBe('/403')
    expect(
      await organizationRoutePath({
        ...member,
        organization: { id: 1, name: 'acme', role: 'org_admin' },
      })
    ).toBe('/organizations')
    expect(
      await organizationRoutePath({
        id: 10,
        username: 'admin',
        role: ROLE.ADMIN,
      })
    ).toBe('/organizations')
    expect(
      await organizationRoutePath({
        id: 100,
        username: 'root',
        role: ROLE.SUPER_ADMIN,
      })
    ).toBe('/organizations')
  })

  it('keeps the team owner as an administrator and prevents removing or demoting them', async () => {
    const user = userEvent.setup()
    vi.mocked(getTeamMembers).mockResolvedValue(
      ok([
        makeTeamMember(),
        makeTeamMember({
          id: 2,
          user_id: 10,
          role: 'user',
          user: {
            id: 10,
            username: 'bob',
            display_name: 'Bob',
            email: 'bob@example.com',
          },
        }),
      ])
    )
    renderWithQueryClient(
      <TeamMembersDialog
        open
        onOpenChange={vi.fn()}
        team={makeTeamResponse({ owner_id: 9 })}
      />
    )

    expect(await screen.findByText('Team owner')).toBeVisible()
    expect(screen.getByText('Member')).toBeVisible()
    expect(
      screen.getAllByRole('button', { name: 'Remove member' })
    ).toHaveLength(1)

    await user.click(screen.getAllByRole('button', { name: 'Edit' })[0])
    expect(
      screen.getByText(
        'Owners are always administrators. Transfer ownership to change the owner.'
      )
    ).toBeVisible()
    expect(screen.getByRole('combobox', { name: 'Role' })).toBeDisabled()
  })

  it('keeps the project owner as an administrator and prevents removing or demoting them', async () => {
    const user = userEvent.setup()
    vi.mocked(getProjectMembers).mockResolvedValue(
      ok([
        makeProjectMember(),
        makeProjectMember({
          id: 2,
          user_id: 10,
          role: 'member',
          user: {
            id: 10,
            username: 'bob',
            display_name: 'Bob',
            email: 'bob@example.com',
          },
        }),
      ])
    )
    renderWithQueryClient(
      <ProjectMembersDialog
        open
        onOpenChange={vi.fn()}
        project={makeProject()}
      />
    )

    expect(await screen.findByText('Project owner')).toBeVisible()
    expect(screen.getByText('Member')).toBeVisible()
    expect(
      screen.getAllByRole('button', { name: 'Remove member' })
    ).toHaveLength(1)

    await user.click(screen.getAllByRole('button', { name: 'Edit' })[0])
    expect(
      screen.getByText(
        'Owners are always administrators. Transfer ownership to change the owner.'
      )
    ).toBeVisible()
    expect(screen.getByRole('combobox', { name: 'Role' })).toBeDisabled()
  })

  it('gates team actions by my_role while keeping member visibility', async () => {
    const user = userEvent.setup()
    setAuthUser(ROLE.USER)

    const memberView = renderTeamActions(makeTeamResponse({ my_role: 'user' }))
    expect(
      screen.queryByRole('button', { name: 'Edit' })
    ).not.toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Open menu' }))
    expect(await screen.findByText('Members')).toBeVisible()
    expect(screen.queryByText('API Keys')).not.toBeInTheDocument()
    expect(screen.queryByText('Quota')).not.toBeInTheDocument()
    expect(screen.queryByText('Transfer owner')).not.toBeInTheDocument()
    expect(screen.queryByText('Delete')).not.toBeInTheDocument()
    memberView.unmount()

    const adminView = renderTeamActions(
      makeTeamResponse({ my_role: 'team_admin' })
    )
    expect(screen.getByRole('button', { name: 'Edit' })).toBeVisible()
    await user.click(screen.getByRole('button', { name: 'Open menu' }))
    expect(await screen.findByText('API Keys')).toBeVisible()
    expect(screen.getByText('Quota')).toBeVisible()
    expect(screen.getByText('Delete')).toBeVisible()
    expect(screen.queryByText('Transfer owner')).not.toBeInTheDocument()
    adminView.unmount()

    const ownerView = renderTeamActions(
      makeTeamResponse({ my_role: 'team_owner' })
    )
    await user.click(screen.getByRole('button', { name: 'Open menu' }))
    expect(await screen.findByText('Transfer owner')).toBeVisible()
    expect(screen.getByText('Delete')).toBeVisible()
    ownerView.unmount()

    const rolelessView = renderTeamActions(makeTeamResponse({ my_role: '' }))
    expect(screen.getByText('-')).toBeVisible()
    expect(
      screen.queryByRole('button', { name: 'Edit' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Open menu' })
    ).not.toBeInTheDocument()
    rolelessView.unmount()

    setAuthUser(ROLE.ADMIN)
    renderTeamActions(makeTeamResponse({ my_role: '' }))
    expect(screen.getByRole('button', { name: 'Edit' })).toBeVisible()
    await user.click(screen.getByRole('button', { name: 'Open menu' }))
    expect(await screen.findByText('Transfer owner')).toBeVisible()
    expect(screen.getByText('Delete')).toBeVisible()
  })

  it('gates project actions by my_role while keeping member visibility', async () => {
    const user = userEvent.setup()
    setAuthUser(ROLE.USER)

    const memberView = renderProjectActions(makeProject({ my_role: 'member' }))
    expect(
      screen.queryByRole('button', { name: 'Edit' })
    ).not.toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Open menu' }))
    expect(await screen.findByText('Members')).toBeVisible()
    expect(screen.queryByText('Quota')).not.toBeInTheDocument()
    expect(screen.queryByText('Transfer owner')).not.toBeInTheDocument()
    expect(screen.queryByText('Delete')).not.toBeInTheDocument()
    memberView.unmount()

    const projectAdminView = renderProjectActions(
      makeProject({ my_role: 'project_admin' })
    )
    expect(screen.getByRole('button', { name: 'Edit' })).toBeVisible()
    await user.click(screen.getByRole('button', { name: 'Open menu' }))
    expect(await screen.findByText('Quota')).toBeVisible()
    expect(screen.getByText('Delete')).toBeVisible()
    expect(screen.queryByText('Transfer owner')).not.toBeInTheDocument()
    projectAdminView.unmount()

    const teamAdminView = renderProjectActions(
      makeProject({ my_role: 'team_admin' })
    )
    expect(screen.getByRole('button', { name: 'Edit' })).toBeVisible()
    await user.click(screen.getByRole('button', { name: 'Open menu' }))
    expect(await screen.findByText('Quota')).toBeVisible()
    expect(screen.getByText('Delete')).toBeVisible()
    expect(screen.queryByText('Transfer owner')).not.toBeInTheDocument()
    teamAdminView.unmount()

    const projectOwnerView = renderProjectActions(
      makeProject({ my_role: 'project_owner' })
    )
    await user.click(screen.getByRole('button', { name: 'Open menu' }))
    expect(await screen.findByText('Transfer owner')).toBeVisible()
    expect(screen.getByText('Delete')).toBeVisible()
    projectOwnerView.unmount()

    const teamOwnerView = renderProjectActions(
      makeProject({ my_role: 'team_owner' })
    )
    await user.click(screen.getByRole('button', { name: 'Open menu' }))
    expect(await screen.findByText('Transfer owner')).toBeVisible()
    teamOwnerView.unmount()

    const orgAdminView = renderProjectActions(
      makeProject({ my_role: 'organization_admin' })
    )
    await user.click(screen.getByRole('button', { name: 'Open menu' }))
    expect(await screen.findByText('Transfer owner')).toBeVisible()
    orgAdminView.unmount()

    const rolelessView = renderProjectActions(makeProject({ my_role: '' }))
    expect(screen.getByText('-')).toBeVisible()
    expect(
      screen.queryByRole('button', { name: 'Open menu' })
    ).not.toBeInTheDocument()
    rolelessView.unmount()

    setAuthUser(ROLE.ADMIN)
    renderProjectActions(makeProject({ my_role: '' }))
    expect(screen.getByRole('button', { name: 'Edit' })).toBeVisible()
    await user.click(screen.getByRole('button', { name: 'Open menu' }))
    expect(await screen.findByText('Transfer owner')).toBeVisible()
    expect(screen.getByText('Delete')).toBeVisible()
  })

  it('shows team and project members read-only to plain members', async () => {
    setAuthUser(ROLE.USER)
    vi.mocked(getTeamMembers).mockResolvedValue(ok([makeTeamMember()]))
    const teamView = renderWithQueryClient(
      <TeamMembersDialog
        open
        onOpenChange={vi.fn()}
        team={makeTeamResponse({ owner_id: 9, my_role: 'user' })}
      />
    )
    expect(await screen.findByText('Team owner')).toBeVisible()
    expect(
      screen.queryByRole('button', { name: 'Add member' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Edit' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Remove member' })
    ).not.toBeInTheDocument()
    teamView.unmount()

    vi.mocked(getProjectMembers).mockResolvedValue(ok([makeProjectMember()]))
    renderWithQueryClient(
      <ProjectMembersDialog
        open
        onOpenChange={vi.fn()}
        project={makeProject({ owner_id: 9, my_role: 'member' })}
      />
    )
    expect(await screen.findByText('Project owner')).toBeVisible()
    expect(
      screen.queryByRole('button', { name: 'Add member' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Edit' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Remove member' })
    ).not.toBeInTheDocument()
  })
})
