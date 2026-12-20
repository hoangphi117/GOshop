"use client";

import Image from "next/image";
import Link from "next/link";
import {
  ShieldCheck,
  Truck,
  RefreshCw,
  Headphones,
  Mail,
  Phone,
  MapPin,
  Flame,
} from "lucide-react";

const SOCIALS = [
  {
    label: "GitHub",
    href: "https://github.com",
    path: "M12 .297c-6.63 0-12 5.373-12 12 0 5.303 3.438 9.8 8.205 11.385.6.113.82-.258.82-.577 0-.285-.01-1.04-.015-2.04-3.338.724-4.042-1.61-4.042-1.61C4.422 18.07 3.633 17.7 3.633 17.7c-1.087-.744.084-.729.084-.729 1.205.084 1.838 1.236 1.838 1.236 1.07 1.835 2.809 1.305 3.495.998.108-.776.417-1.305.76-1.605-2.665-.3-5.466-1.332-5.466-5.93 0-1.31.465-2.38 1.235-3.22-.135-.303-.54-1.523.105-3.176 0 0 1.005-.322 3.3 1.23.96-.267 1.98-.399 3-.405 1.02.006 2.04.138 3 .405 2.28-1.552 3.285-1.23 3.285-1.23.645 1.653.24 2.873.12 3.176.765.84 1.23 1.91 1.23 3.22 0 4.61-2.805 5.625-5.475 5.92.42.36.81 1.096.81 2.22 0 1.606-.015 2.896-.015 3.286 0 .315.21.69.825.57C20.565 22.092 24 17.592 24 12.297c0-6.627-5.373-12-12-12",
  },
  {
    label: "Discord",
    href: "https://discord.com",
    path: "M20.317 4.3698a19.7913 19.7913 0 00-4.8851-1.5152.0741.0741 0 00-.0785.0371c-.211.3753-.4447.8648-.6083 1.2495-1.8447-.2762-3.68-.2762-5.4868 0-.1636-.3933-.4058-.8742-.6177-1.2495a.077.077 0 00-.0785-.037 19.7363 19.7363 0 00-4.8852 1.515.0699.0699 0 00-.0321.0277C.5334 9.0458-.319 13.5799.0992 18.0578a.0824.0824 0 00.0312.0561c2.0528 1.5076 4.0413 2.4228 5.9929 3.0294a.0777.0777 0 00.0842-.0276c.4616-.6304.8731-1.2952 1.226-1.9942a.076.076 0 00-.0416-.1057c-.6528-.2476-1.2743-.5495-1.8722-.8923a.077.077 0 01-.0076-.1277c.1258-.0943.2517-.1923.3718-.2914a.0743.0743 0 01.0776-.0105c3.9278 1.7933 8.18 1.7933 12.0614 0a.0739.0739 0 01.0785.0095c.1202.099.246.1981.3728.2924a.077.077 0 01-.0066.1276 12.2986 12.2986 0 01-1.873.8914.0766.0766 0 00-.0407.1067c.3604.698.7719 1.3628 1.225 1.9932a.076.076 0 00.0842.0286c1.961-.6067 3.9495-1.5219 6.0023-3.0294a.077.077 0 00.0313-.0552c.5004-5.177-.8382-9.6739-3.5485-13.6604a.061.061 0 00-.0312-.0286zM8.02 15.3312c-1.1825 0-2.1569-1.0857-2.1569-2.419 0-1.3332.9555-2.4189 2.157-2.4189 1.2108 0 2.1757 1.0952 2.1568 2.419 0 1.3332-.9555 2.4189-2.1569 2.4189zm7.9748 0c-1.1825 0-2.1569-1.0857-2.1569-2.419 0-1.3332.9554-2.4189 2.1569-2.4189 1.2108 0 2.1757 1.0952 2.1568 2.419 0 1.3332-.946 2.4189-2.1568 2.4189Z",
  },
  {
    label: "Twitter X",
    href: "https://x.com",
    path: "M18.901 1.153h3.68l-8.04 9.19L24 22.846h-7.406l-5.8-7.584-6.638 7.584H.474l8.6-9.83L0 1.154h7.594l5.243 6.932ZM17.61 20.644h2.039L6.486 3.24H4.298Z",
  },
  {
    label: "YouTube",
    href: "https://youtube.com",
    path: "M23.498 6.186a3.016 3.016 0 0 0-2.122-2.136C19.505 3.545 12 3.545 12 3.545s-7.505 0-9.377.505A3.017 3.017 0 0 0 .502 6.186C0 8.07 0 12 0 12s0 3.93.502 5.814a3.016 3.016 0 0 0 2.122 2.136c1.871.505 9.376.505 9.376.505s7.505 0 9.377-.505a3.015 3.015 0 0 0 2.122-2.136C24 15.93 24 12 24 12s0-3.93-.502-5.814zM9.545 15.568V8.432L15.818 12l-6.273 3.568z",
  },
];

const TRUST_PILLARS = [
  {
    icon: ShieldCheck,
    title: "Genuine Hardware",
    description: "Verified gear from authorized distributors",
  },
  {
    icon: Truck,
    title: "Nationwide GHN Shipping",
    description: "Free shipping on orders over 500,000₫",
  },
  {
    icon: RefreshCw,
    title: "30-Day Returns",
    description: "Clear replacement & refund coverage",
  },
  {
    icon: Headphones,
    title: "Dedicated Support",
    description: "Live chat, hotline & email (8:00–21:00)",
  },
];

export function Footer() {
  return (
    <footer className="mt-auto font-body">
      {/* 1. Light Pre-Footer Trust & Service Strip (GearVN retail rhythm) */}
      <div className="bg-white border-t border-[#E5E5E5]">
        <div className="max-w-7xl mx-auto px-4 sm:px-6 py-5">
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4 lg:gap-0 lg:divide-x lg:divide-[#ECECEC]">
            {TRUST_PILLARS.map((pillar) => {
              const Icon = pillar.icon;
              return (
                <div
                  key={pillar.title}
                  className="flex items-center gap-3 lg:px-5 first:lg:pl-0 last:lg:pr-0"
                >
                  <Icon
                    className="w-6 h-6 text-[#007D9C] shrink-0"
                    aria-hidden="true"
                  />
                  <div className="min-w-0">
                    <p className="text-sm font-bold text-[#262626] font-heading leading-tight">
                      {pillar.title}
                    </p>
                    <p className="text-xs text-[#737373] mt-0.5 leading-snug">
                      {pillar.description}
                    </p>
                  </div>
                </div>
              );
            })}
          </div>
        </div>
      </div>

      {/* 2. Deep Go-Navy 5-Column Directory */}
      <div className="bg-[#071F2C] text-[#B0CDD9] border-t border-[#00384D]">
        <div className="max-w-7xl mx-auto px-4 sm:px-6 py-10">
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-12 gap-8">
            {/* Column 1: Brand & Socials */}
            <div className="lg:col-span-3 space-y-3.5">
              <Link href="/" className="inline-block">
                <Image
                  src="/navbar_logo.png"
                  alt="GOshop Logo"
                  width={340}
                  height={200}
                  className="h-10 sm:h-12 w-auto object-contain"
                />
              </Link>
              <p className="text-xs text-[#B0CDD9] leading-relaxed max-w-xs">
                Online retail store for laptops, peripherals, audio gear, and
                smart devices—backed by clear specs and tracked GHN delivery.
              </p>
              <div className="flex items-center gap-2 pt-1">
                {SOCIALS.map(({ label, href, path }) => (
                  <a
                    key={label}
                    href={href}
                    target="_blank"
                    rel="noreferrer"
                    aria-label={label}
                    className="w-8 h-8 rounded-full bg-white/10 hover:bg-[#00ADD8] hover:text-[#071F2C] flex items-center justify-center text-white transition-colors"
                  >
                    <svg
                      className="w-4 h-4 fill-current"
                      viewBox="0 0 24 24"
                      aria-hidden="true"
                    >
                      <path d={path} />
                    </svg>
                  </a>
                ))}
              </div>
            </div>

            {/* Column 2: Support Hotlines */}
            <div className="lg:col-span-3 space-y-3">
              <h2 className="text-xs font-bold uppercase text-white font-heading">
                Support Hotlines
              </h2>
              <ul className="space-y-2 text-xs text-[#B0CDD9]">
                <li className="flex items-center gap-2">
                  <Phone
                    className="w-3.5 h-3.5 text-[#00ADD8] shrink-0"
                    aria-hidden="true"
                  />
                  <span>
                    Sales:{" "}
                    <a
                      href="tel:19006868"
                      className="font-bold text-[#7CE7FF] hover:underline"
                    >
                      1900-6868
                    </a>{" "}
                    (8:00–21:00)
                  </span>
                </li>
                <li className="flex items-center gap-2">
                  <Phone
                    className="w-3.5 h-3.5 text-[#00ADD8] shrink-0"
                    aria-hidden="true"
                  />
                  <span>
                    Warranty:{" "}
                    <a
                      href="tel:19006869"
                      className="font-bold text-[#7CE7FF] hover:underline"
                    >
                      1900-6869
                    </a>{" "}
                    (8:00–21:00)
                  </span>
                </li>
                <li className="flex items-center gap-2">
                  <Mail
                    className="w-3.5 h-3.5 text-[#00ADD8] shrink-0"
                    aria-hidden="true"
                  />
                  <a
                    href="mailto:support@goshop.com"
                    className="hover:text-white transition-colors"
                  >
                    support@goshop.com
                  </a>
                </li>
                <li className="flex items-start gap-2">
                  <MapPin
                    className="w-3.5 h-3.5 text-[#00ADD8] shrink-0 mt-0.5"
                    aria-hidden="true"
                  />
                  <span>District 1, Ho Chi Minh City, Vietnam</span>
                </li>
              </ul>
            </div>

            {/* Column 3: About & Policies */}
            <div className="lg:col-span-2 space-y-3">
              <h2 className="text-xs font-bold uppercase text-white font-heading">
                About &amp; Policies
              </h2>
              <ul className="space-y-2 text-xs text-[#B0CDD9]">
                <li>
                  <Link
                    href="/about"
                    className="hover:text-white transition-colors"
                  >
                    About GOshop
                  </Link>
                </li>
                <li>
                  <Link
                    href="/contact"
                    className="hover:text-white transition-colors"
                  >
                    Contact Support
                  </Link>
                </li>
                <li>
                  <Link
                    href="/return-policy"
                    className="hover:text-white transition-colors"
                  >
                    30-Day Return Policy
                  </Link>
                </li>
                <li>
                  <Link
                    href="/shipping-policy"
                    className="hover:text-white transition-colors"
                  >
                    Shipping Policy
                  </Link>
                </li>
                <li>
                  <Link
                    href="/terms"
                    className="hover:text-white transition-colors"
                  >
                    Terms of Service
                  </Link>
                </li>
                <li>
                  <Link
                    href="/privacy"
                    className="hover:text-white transition-colors"
                  >
                    Privacy Policy
                  </Link>
                </li>
              </ul>
            </div>

            {/* Column 4: Shop & Guides */}
            <div className="lg:col-span-2 space-y-3">
              <h2 className="text-xs font-bold uppercase text-white font-heading">
                Shop &amp; Guides
              </h2>
              <ul className="space-y-2 text-xs text-[#B0CDD9]">
                <li>
                  <Link
                    href="/products"
                    className="hover:text-white transition-colors"
                  >
                    All Products
                  </Link>
                </li>
                <li>
                  <Link
                    href="/#deals"
                    className="hover:text-[#FF8A50] transition-colors inline-flex items-center gap-1 font-semibold text-[#F26522]"
                  >
                    <Flame className="w-3.5 h-3.5" aria-hidden="true" />
                    <span>Flash Deals</span>
                  </Link>
                </li>
                <li>
                  <Link
                    href="/products?sort=sales_desc"
                    className="hover:text-white transition-colors"
                  >
                    Best Sellers
                  </Link>
                </li>
                <li>
                  <Link
                    href="/account/orders"
                    className="hover:text-white transition-colors"
                  >
                    Track Your Order
                  </Link>
                </li>
                <li>
                  <Link
                    href="/account/returns"
                    className="hover:text-white transition-colors"
                  >
                    Return Requests
                  </Link>
                </li>
                <li>
                  <Link
                    href="/faq"
                    className="hover:text-white transition-colors"
                  >
                    Help Center &amp; FAQ
                  </Link>
                </li>
              </ul>
            </div>

            {/* Column 5: Payment & Shipping Partners */}
            <div className="lg:col-span-2 space-y-4">
              <div className="space-y-2.5">
                <h2 className="text-xs font-bold uppercase text-white font-heading">
                  Payment Methods
                </h2>
                <div className="flex flex-wrap items-center gap-1.5">
                  <span className="inline-flex items-center px-2 py-1 rounded-[4px] bg-white text-[#A50064] font-bold text-sm">
                    MoMo
                  </span>
                  <span className="inline-flex items-center px-2 py-1 rounded-[4px] bg-white text-[#005BAA] font-bold text-sm">
                    VNPAY
                  </span>
                  <span className="inline-flex items-center px-2 py-1 rounded-[4px] bg-[#1A1F71] text-white font-bold text-sm">
                    Visa
                  </span>
                  <span className="inline-flex items-center px-2 py-1 rounded-[4px] bg-[#222222] text-white font-bold text-sm">
                    Mastercard
                  </span>
                  <span className="inline-flex items-center px-2 py-1 rounded-[4px] bg-white/10 text-white border border-white/15 font-semibold text-sm">
                    COD
                  </span>
                </div>
              </div>

              <div className="space-y-2">
                <h2 className="text-xs font-bold uppercase text-white font-heading">
                  Shipping Partner
                </h2>
                <div className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-[4px] bg-[#F26522]/15 border border-[#F26522]/40 text-[#FF8A50] text-sm font-bold">
                  <Truck className="w-3.5 h-3.5" aria-hidden="true" />
                  <span>GHN Express</span>
                </div>
              </div>
            </div>
          </div>
        </div>

        {/* 3. Bottom Legal & Copyright Bar */}
        <div className="border-t border-[#00384D]">
          <div className="max-w-7xl mx-auto px-4 sm:px-6 py-4 flex flex-col sm:flex-row items-center justify-between gap-2 text-xs text-[#8AB0C0]">
            <p>
              &copy; {new Date().getFullYear()} GOshop. All rights reserved.
            </p>
            <p>Genuine tech &amp; gaming gear storefront.</p>
          </div>
        </div>
      </div>
    </footer>
  );
}
