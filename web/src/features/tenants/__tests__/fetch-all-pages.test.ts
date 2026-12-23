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
import { describe, expect, it, vi } from 'vitest'

import { fetchAllPages } from '../lib/fetch-all-pages'
import type { ApiResponse, PageData } from '../types'

function page<T>(
  items: T[],
  total: number,
  pageNumber: number,
  pageSize = 100
): ApiResponse<PageData<T>> {
  return {
    success: true,
    message: '',
    data: { page: pageNumber, page_size: pageSize, total, items },
  }
}

describe('fetchAllPages', () => {
  it('merges every page until the reported total is reached', async () => {
    const fetchPage = vi
      .fn()
      .mockResolvedValueOnce(page([1, 2], 3, 1, 2))
      .mockResolvedValueOnce(page([3], 3, 2, 2))

    const result = await fetchAllPages(fetchPage)

    expect(fetchPage).toHaveBeenCalledTimes(2)
    expect(fetchPage).toHaveBeenNthCalledWith(1, 1)
    expect(fetchPage).toHaveBeenNthCalledWith(2, 2)
    expect(result.success).toBe(true)
    expect(result.data?.items).toEqual([1, 2, 3])
    expect(result.data?.total).toBe(3)
  })

  it('returns the first failed response unchanged', async () => {
    const failure: ApiResponse<PageData<number>> = {
      success: false,
      message: 'boom',
    }
    const fetchPage = vi.fn().mockResolvedValue(failure)

    const result = await fetchAllPages(fetchPage)

    expect(result).toBe(failure)
    expect(fetchPage).toHaveBeenCalledTimes(1)
  })

  it('returns a later failed response so callers can surface the error', async () => {
    const failure: ApiResponse<PageData<number>> = {
      success: false,
      message: 'page 2 failed',
    }
    const fetchPage = vi
      .fn()
      .mockResolvedValueOnce(page([1], 2, 1, 1))
      .mockResolvedValueOnce(failure)

    const result = await fetchAllPages(fetchPage)

    expect(result).toBe(failure)
    expect(fetchPage).toHaveBeenCalledTimes(2)
  })

  it('stops when an empty page is returned before the total is reached', async () => {
    const fetchPage = vi
      .fn()
      .mockResolvedValueOnce(page([1], 5, 1, 1))
      .mockResolvedValueOnce(page([], 5, 2, 1))

    const result = await fetchAllPages(fetchPage)

    expect(fetchPage).toHaveBeenCalledTimes(2)
    expect(result.data?.items).toEqual([1])
    expect(result.data?.total).toBe(5)
  })

  it('does not request another page when the first page already covers the total', async () => {
    const fetchPage = vi.fn().mockResolvedValue(page([1, 2], 2, 1))

    const result = await fetchAllPages(fetchPage)

    expect(fetchPage).toHaveBeenCalledTimes(1)
    expect(result.data?.items).toEqual([1, 2])
  })
})
