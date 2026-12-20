"use client";

import React from "react";
import Link from "next/link";
import Image from "next/image";
import type { Product } from "@/lib/api-server";
import { formatCurrency } from "@/lib/format";
import { getImageUrl } from "@/lib/utils";
import { Package, Star } from "lucide-react";
import { ProductSpecBadges } from "./product-spec-badges";

interface ProductCardProps {
  product: Product;
}

export function ProductCard({ product }: ProductCardProps) {
  // Primary product image
  const rawImg =
    product.images?.find((img) => img.is_primary)?.image_url ||
    product.images?.[0]?.image_url ||
    product.image_url ||
    "";
  const primaryImg = getImageUrl(rawImg);

  const isInStock = (product.stock ?? 0) > 0;
  const isLowStock = isInStock && (product.stock ?? 0) <= 5;
  const hasDiscount = Boolean(
    product.compare_at_price && product.compare_at_price > product.price,
  );
  const discountPercent = hasDiscount
    ? Math.round(
        ((product.compare_at_price! - product.price) /
          product.compare_at_price!) *
          100,
      )
    : 0;

  const ratingScore = product.rating ?? 0;
  const reviewsCount = product.reviews_count ?? 0;
  const hasReviews = reviewsCount > 0 && ratingScore > 0;

  const productUrl = `/products/${encodeURIComponent(product.slug || product.uuid)}`;

  return (
    <article className="group relative rounded-lg bg-white border border-[#ECECEC] p-3 flex flex-col justify-between hover:border-[#007D9C]/55 hover:shadow-[0_4px_16px_rgba(15,23,42,0.06)] transition-[border-color,box-shadow] duration-200 h-full min-w-0 overflow-hidden">
      <div>
        {/* Product Image Thumbnail (4:3 contain — retail spec card) */}
        <div className="relative aspect-[4/3] w-full rounded-[6px] overflow-hidden bg-[#FAFAFA] mb-2.5 flex items-center justify-center">
          {primaryImg ? (
            <Image
              src={primaryImg}
              alt={product.name}
              fill
              sizes="(max-width: 640px) 50vw, (max-width: 1024px) 33vw, 20vw"
              className="object-contain p-2"
            />
          ) : (
            <div className="flex flex-col items-center justify-center text-[#737373] p-4">
              <Package className="w-7 h-7 text-slate-300 mb-1" />
              <span className="text-sm font-medium text-[#737373]">
                No Image
              </span>
            </div>
          )}

          {/* Inventory alert badge only when low stock or out of stock */}
          {!isInStock ? (
            <span className="absolute top-1.5 left-1.5 px-2 py-0.5 rounded-[4px] bg-slate-800/90 text-white text-sm font-semibold z-10">
              Out of Stock
            </span>
          ) : isLowStock ? (
            <span className="absolute top-1.5 left-1.5 px-2 py-0.5 rounded-[4px] bg-[#FFF0E8] text-[#D94A00] text-sm font-semibold z-10">
              Only {product.stock} left
            </span>
          ) : null}

          {/* Direct Link Overlay */}
          <Link
            href={productUrl}
            className="absolute inset-0 z-0"
            aria-label={`View details of ${product.name}`}
          />
        </div>

        {/* Product Title (selectable so shoppers can copy model codes) */}
        <Link
          href={productUrl}
          className="block text-[#262626] group-hover:text-[#007D9C] transition-colors"
        >
          <h3 className="text-sm leading-[20px] font-semibold line-clamp-2 select-text font-heading">
            {product.name}
          </h3>
        </Link>

        {/* Specifications Key Badges (#F5F5F5 retail spec box) */}
        <ProductSpecBadges
          specifications={
            product.specifications as Record<string, unknown> | undefined
          }
          productName={product.name}
        />
      </div>

      {/* Pricing & Rating */}
      <div className="pt-2.5 mt-2.5 border-t border-[#F0F0F0] flex flex-col gap-1 min-w-0">
        {hasDiscount && (
          <div className="flex items-center gap-1.5 min-w-0">
            <span className="text-[13px] text-[#737373] line-through truncate font-body">
              {formatCurrency(product.compare_at_price)}
            </span>
            <span className="shrink-0 px-1.5 py-0.5 rounded-[4px] bg-[#FFF0E8] text-[#D94A00] text-sm leading-none font-bold font-heading">
              -{discountPercent}%
            </span>
          </div>
        )}

        <span
          className={`text-base sm:text-lg lg:text-[19px] leading-tight font-medium truncate font-heading ${
            hasDiscount ? "text-[#E5530E]" : "text-[#007D9C]"
          }`}
        >
          {formatCurrency(product.price)}
        </span>

        {hasReviews && (
          <div
            className="inline-flex items-center gap-1.5 text-[12px] text-[#525252] mt-0.5"
            title={`Rating: ${ratingScore.toFixed(1)} / 5.0 (${reviewsCount} reviews)`}
          >
            <div
              className="relative inline-flex items-center shrink-0"
              aria-hidden="true"
            >
              <div className="flex items-center gap-0.5 text-slate-200">
                {[0, 1, 2, 3, 4].map((idx) => (
                  <Star
                    key={idx}
                    className="w-3 h-3 fill-slate-200 text-slate-200"
                  />
                ))}
              </div>
              <div
                className="absolute inset-y-0 left-0 flex items-center gap-0.5 overflow-hidden text-amber-400"
                style={{
                  width: `${Math.min(100, Math.max(0, (ratingScore / 5) * 100))}%`,
                }}
              >
                {[0, 1, 2, 3, 4].map((idx) => (
                  <Star
                    key={idx}
                    className="w-3 h-3 fill-amber-400 text-amber-400 shrink-0"
                  />
                ))}
              </div>
            </div>
            <span className="font-semibold text-[#262626]">
              {ratingScore.toFixed(1)}
            </span>
            <span className="text-[#737373]">({reviewsCount})</span>
          </div>
        )}
      </div>
    </article>
  );
}
