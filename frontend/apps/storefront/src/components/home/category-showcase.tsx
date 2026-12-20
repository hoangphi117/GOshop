"use client";

import React from "react";
import Link from "next/link";
import Image from "next/image";
import { ArrowRight, Package } from "lucide-react";
import type { Category } from "@/lib/api-server";

interface CategoryShowcaseProps {
  categories?: Category[];
}

// Fallback images for the seeded category slugs, used only when the category
// row has no image_url of its own.
const CATEGORY_IMAGE_MAP: Record<string, string> = {
  "smartphones-tablets":
    "https://images.unsplash.com/photo-1561154464-82e9adf32764?w=800",
  "laptops-computers":
    "https://images.unsplash.com/photo-1588872657578-7efd1f1555ed?w=800",
  "audio-sound":
    "https://images.unsplash.com/photo-1590658268037-6bf12165a8df?w=800",
  "smartwatches-wearables":
    "https://images.unsplash.com/photo-1523275335684-37898b6baf30?w=800",
  "gaming-consoles":
    "https://images.unsplash.com/photo-1606813907291-d86efa9b94db?w=800",
  "cameras-photography":
    "https://images.unsplash.com/photo-1502920917128-1aa500764cbd?w=800",
  "smart-home-appliances":
    "https://images.unsplash.com/photo-1585771724684-38269d6639fd?w=800",
  "accessories-cables":
    "https://images.unsplash.com/photo-1609081219090-a6d8173087ec?w=800",
};

export function CategoryShowcase({ categories = [] }: CategoryShowcaseProps) {
  if (categories.length === 0) {
    return null;
  }

  return (
    <section
      id="categories"
      aria-label="Shop by Category"
      className="w-full max-w-7xl mx-auto px-4 sm:px-6 mb-4"
    >
      <div className="bg-white rounded-md px-3 py-3 sm:px-4 sm:py-3.5">
        <div className="flex items-center justify-between gap-3 mb-2.5">
          <h2
            id="categories-heading"
            className="text-lg sm:text-xl font-medium text-[#262626] tracking-tight font-heading"
          >
            Categories
          </h2>
          <Link
            href="/products"
            className="text-[#007D9C] hover:text-[#00637C] font-semibold text-sm inline-flex items-center gap-1 font-heading transition-colors"
          >
            <span>View all</span>
            <ArrowRight className="w-4 h-4" aria-hidden="true" />
          </Link>
        </div>

        {/* Single-row quick category shortcut strip (GearVN retail rhythm) */}
        <div className="flex lg:grid lg:grid-cols-8 gap-2 sm:gap-2.5 overflow-x-auto custom-scrollbar pb-1 lg:pb-0">
          {categories.map((cat) => {
            const catImage =
              cat.image_url || CATEGORY_IMAGE_MAP[cat.slug] || null;
            const displayName = cat.category_name || cat.name || cat.slug;

            return (
              <Link
                key={cat.uuid || cat.slug}
                href={`/products?category=${cat.slug}`}
                className="group shrink-0 w-[92px] sm:w-[104px] lg:w-auto flex flex-col items-center text-center rounded-lg p-2 border border-transparent hover:border-[#E5E5E5] hover:bg-[#FAFAFA] transition-colors"
                title={cat.description || displayName}
              >
                <div className="relative w-14 h-14 sm:w-16 sm:h-16 rounded-lg bg-[#F5F5F5] overflow-hidden flex items-center justify-center mb-1.5">
                  {catImage ? (
                    <Image
                      src={catImage}
                      alt=""
                      fill
                      sizes="64px"
                      className="object-cover"
                    />
                  ) : (
                    <Package
                      className="w-6 h-6 text-[#007D9C]/50"
                      aria-hidden="true"
                    />
                  )}
                </div>

                <span className="text-xs sm:text-[13px] font-semibold text-[#262626] leading-snug line-clamp-2 font-heading group-hover:text-[#007D9C] transition-colors">
                  {displayName}
                </span>
              </Link>
            );
          })}
        </div>
      </div>
    </section>
  );
}
