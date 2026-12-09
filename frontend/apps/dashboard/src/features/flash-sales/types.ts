export type FlashSaleStatus = 'scheduled' | 'active' | 'ended' | 'cancelled'

export interface FlashSaleItem {
  product_uuid: string
  variant_uuid?: string
  product_name?: string
  slug?: string
  image_url?: string
  original_price?: number
  sale_price: number
  quota: number
  sold_count?: number
  remaining?: number
  per_user_limit: number
}

export interface FlashSale {
  uuid: string
  title: string
  starts_at: string
  ends_at: string
  status: FlashSaleStatus
  created_at?: string
  updated_at?: string
  items: FlashSaleItem[]
}

export interface FlashSalePagination {
  page?: number
  limit?: number
  total_records?: number
  total_pages?: number
  has_next?: boolean
  has_prev?: boolean
}

export interface FlashSaleListResult {
  data: FlashSale[]
  pagination?: FlashSalePagination
}

export interface FlashSaleItemPayload {
  product_uuid: string
  variant_uuid?: string
  sale_price: number
  quota: number
  per_user_limit: number
}

export interface CreateFlashSalePayload {
  title: string
  starts_at: string
  ends_at: string
  items: FlashSaleItemPayload[]
}

export interface UpdateFlashSalePayload {
  title?: string
  starts_at?: string
  ends_at?: string
  action?: 'cancel'
  items?: FlashSaleItemPayload[]
}
