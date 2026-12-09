import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/lib/api'
import type {
  CreateFlashSalePayload,
  FlashSale,
  FlashSaleListResult,
  FlashSalePagination,
  FlashSaleStatus,
  UpdateFlashSalePayload,
} from '../types'

export interface FlashSaleQueryParams {
  page?: number
  limit?: number
  status?: FlashSaleStatus | 'all'
}

function formatApiError(error: unknown, fallback: string): string {
  if (!error) return fallback
  if (typeof error === 'string') return error
  if (typeof error === 'object') {
    const errObj = error as Record<string, unknown>
    if (typeof errObj.error === 'string' && errObj.error) return errObj.error
    if (typeof errObj.message === 'string' && errObj.message) return errObj.message
    if (typeof errObj.detail === 'string' && errObj.detail) return errObj.detail
    if (typeof errObj.error === 'object' && errObj.error !== null) {
      const messages = Object.values(errObj.error as Record<string, unknown>)
        .map((v) => (typeof v === 'string' ? v : JSON.stringify(v)))
        .filter(Boolean)
      if (messages.length > 0) return messages.join(', ')
    }
  }
  return fallback
}

export function useFlashSales(params: FlashSaleQueryParams = {}) {
  return useQuery<FlashSaleListResult>({
    queryKey: ['adminFlashSales', params],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/admin/flash-sales', {
        params: {
          query: {
            page: params.page ?? 1,
            limit: params.limit ?? 10,
            status:
              params.status && params.status !== 'all'
                ? params.status
                : undefined,
          },
        },
      })
      if (error) {
        throw new Error(formatApiError(error, 'Failed to fetch flash sales'))
      }
      const envelope = data as {
        data?: FlashSale[]
        pagination?: FlashSalePagination
      }
      return {
        data: Array.isArray(envelope?.data) ? envelope.data : [],
        pagination: envelope?.pagination,
      }
    },
  })
}

export function useFlashSaleMutations() {
  const queryClient = useQueryClient()

  const invalidate = () => {
    queryClient.invalidateQueries({ queryKey: ['adminFlashSales'] })
  }

  const createFlashSale = useMutation({
    mutationFn: async (payload: CreateFlashSalePayload) => {
      const { data, error } = await api.POST('/api/v1/admin/flash-sales', {
        body: payload,
      })
      if (error) {
        throw new Error(formatApiError(error, 'Failed to create flash sale'))
      }
      return data
    },
    onSuccess: invalidate,
  })

  const updateFlashSale = useMutation({
    mutationFn: async ({
      uuid,
      payload,
    }: {
      uuid: string
      payload: UpdateFlashSalePayload
    }) => {
      const { data, error } = await api.PATCH(
        '/api/v1/admin/flash-sales/{uuid}',
        {
          params: { path: { uuid } },
          body: payload,
        }
      )
      if (error) {
        throw new Error(formatApiError(error, 'Failed to update flash sale'))
      }
      return data
    },
    onSuccess: invalidate,
  })

  const resyncFlashSale = useMutation({
    mutationFn: async (uuid: string) => {
      const { data, error } = await api.POST(
        '/api/v1/admin/flash-sales/{uuid}/resync',
        {
          params: { path: { uuid } },
        }
      )
      if (error) {
        throw new Error(
          formatApiError(error, 'Failed to resync flash sale Redis counters')
        )
      }
      return data
    },
    onSuccess: invalidate,
  })

  const deleteFlashSale = useMutation({
    mutationFn: async (uuid: string) => {
      const { data, error } = await api.DELETE(
        '/api/v1/admin/flash-sales/{uuid}',
        {
          params: { path: { uuid } },
        }
      )
      if (error) {
        throw new Error(formatApiError(error, 'Failed to delete flash sale'))
      }
      return data
    },
    onSuccess: invalidate,
  })

  return {
    createFlashSale,
    updateFlashSale,
    resyncFlashSale,
    deleteFlashSale,
  }
}
