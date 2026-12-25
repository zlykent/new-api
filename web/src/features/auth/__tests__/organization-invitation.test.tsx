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
  RouterProvider,
} from '@tanstack/react-router'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { Toaster } from '@/components/ui/sonner'
import { api } from '@/lib/api'
import { STATUS_QUERY_KEY } from '@/lib/status-query'

import { createOAuthAuthorization, wechatLoginByCode } from '../api'
import { SignUp } from '../sign-up'
import type { SystemStatus } from '../types'

function ok<T>(data: T) {
  return { success: true, message: '', data }
}

async function renderSignUp(status: SystemStatus) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  client.setQueryData(STATUS_QUERY_KEY, status)
  const rootRoute = createRootRoute()
  const signUpRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/sign-up',
    component: SignUp,
  })
  const signInRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/sign-in',
    component: () => null,
  })
  const router = createRouter({
    routeTree: rootRoute.addChildren([signUpRoute, signInRoute]),
    history: createMemoryHistory({ initialEntries: ['/sign-up'] }),
  })
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
      <Toaster />
    </QueryClientProvider>
  )
  await screen.findByRole('heading', { level: 2 })
}

async function fillAndSubmitRegistration() {
  const user = userEvent.setup()
  await user.type(screen.getByLabelText('Username'), 'newuser')
  await user.type(screen.getByLabelText('Password'), 'password123')
  await user.type(screen.getByLabelText('Confirm password'), 'password123')
  await user.click(screen.getByRole('button', { name: 'Create account' }))
}

beforeEach(() => {
  window.localStorage.clear()
})

afterEach(() => {
  window.history.replaceState({}, '', '/')
  vi.unstubAllGlobals()
})

it('shows a valid invitation preview and registers with the invite token', async () => {
  window.history.replaceState({}, '', '/sign-up?invite=invite-token')
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/invitation/invite-token') {
      return {
        data: ok({
          valid: true,
          organization_name: 'acme',
          organization_display_name: 'Acme Corp',
          expires_at: 0,
          max_uses: 5,
          used_count: 1,
        }),
      }
    }
    return { data: ok(null) }
  })
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValue({ data: { success: true, message: '' } })
  await renderSignUp({ email_verification: false })

  expect(await screen.findByText('Organization invitation')).toBeVisible()
  expect(
    await screen.findByText(
      'You have been invited to join Acme Corp. Signing up will add you to this organization automatically.'
    )
  ).toBeVisible()
  expect(get).toHaveBeenCalledWith(
    '/api/invitation/invite-token',
    expect.objectContaining({
      skipAuthRefresh: true,
      skipBusinessError: true,
      skipErrorHandler: true,
    })
  )

  await fillAndSubmitRegistration()

  await waitFor(() => expect(post).toHaveBeenCalledTimes(1))
  const [url, body] = post.mock.calls[0]
  expect(url).toBe('/api/user/register')
  expect(body).toMatchObject({
    username: 'newuser',
    password: 'password123',
    invite_token: 'invite-token',
    turnstile: '',
  })
})

it('keeps sign-up available without an invite token when the link is invalid', async () => {
  window.history.replaceState({}, '', '/sign-up?invite=bad-token')
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/invitation/bad-token') {
      return { data: ok({ valid: false }) }
    }
    return { data: ok(null) }
  })
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValue({ data: { success: true, message: '' } })
  await renderSignUp({ email_verification: false })

  expect(
    await screen.findByText(
      'This invite link is invalid or has expired. You can still sign up, but you will not join an organization.'
    )
  ).toBeVisible()
  expect(
    screen.queryByText(/You have been invited to join/)
  ).not.toBeInTheDocument()

  await fillAndSubmitRegistration()

  await waitFor(() => expect(post).toHaveBeenCalledTimes(1))
  const body = post.mock.calls[0][1] as Record<string, unknown>
  expect(body.invite_token).toBeUndefined()
})

it('forwards the invitation token through the WeChat sign-up dialog', async () => {
  window.history.replaceState({}, '', '/sign-up?invite=invite-token')
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/invitation/invite-token') {
      return { data: ok({ valid: true, organization_name: 'acme' }) }
    }
    return { data: ok(null) }
  })
  const user = userEvent.setup()
  await renderSignUp({ email_verification: false, wechat_login: true })

  expect(
    await screen.findByText(
      'You have been invited to join acme. Signing up will add you to this organization automatically.'
    )
  ).toBeVisible()
  await user.click(screen.getByRole('button', { name: /Continue with WeChat/ }))
  const dialog = await screen.findByRole('dialog')
  await user.type(within(dialog).getByLabelText('Verification code'), 'wx-code')
  await user.click(within(dialog).getByRole('button', { name: 'Confirm' }))

  await waitFor(() =>
    expect(get).toHaveBeenCalledWith('/api/oauth/wechat', {
      params: { code: 'wx-code', invite_token: 'invite-token' },
    })
  )
})

it('forwards the invitation token only for login OAuth initialization', async () => {
  window.history.replaceState({}, '', '/sign-up?invite=invite-token')
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: true, data: { flow_token: 'flow-state' } },
  })

  const loginResult = await createOAuthAuthorization('github', 'login')
  expect(loginResult.state).toBe('flow-state')
  expect(post).toHaveBeenCalledWith(
    '/api/oauth/state',
    expect.objectContaining({
      provider: 'github',
      intent: 'login',
      invite_token: 'invite-token',
    }),
    expect.objectContaining({
      skipAuthRefresh: true,
      skipBusinessError: true,
    })
  )

  post.mockClear()
  await createOAuthAuthorization('github', 'bind')
  const bindBody = post.mock.calls[0][1] as Record<string, unknown>
  expect(bindBody.intent).toBe('bind')
  expect(bindBody.invite_token).toBeUndefined()
})

it('omits OAuth invitation tokens longer than the backend limit', async () => {
  window.history.replaceState({}, '', `/sign-up?invite=${'a'.repeat(65)}`)
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: true, data: { flow_token: 'flow-state' } },
  })

  await createOAuthAuthorization('github', 'login')
  const body = post.mock.calls[0][1] as Record<string, unknown>
  expect(body.invite_token).toBeUndefined()
})

it('forwards a trimmed invitation token to the WeChat login endpoint', async () => {
  const get = vi
    .spyOn(api, 'get')
    .mockResolvedValue({ data: { success: true, message: '' } })

  await wechatLoginByCode('wechat-code', ' token ')
  expect(get).toHaveBeenLastCalledWith('/api/oauth/wechat', {
    params: { code: 'wechat-code', invite_token: 'token' },
  })

  await wechatLoginByCode('wechat-code', '   ')
  expect(get).toHaveBeenLastCalledWith('/api/oauth/wechat', {
    params: { code: 'wechat-code' },
  })
})
