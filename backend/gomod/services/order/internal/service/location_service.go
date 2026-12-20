package service

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	v1dto "goshop/services/order/internal/dto"
	"goshop/shared/pkg/cache"
	"goshop/shared/pkg/logger"
	"goshop/shared/pkg/shipping"
	"goshop/shared/pkg/utils"

	"golang.org/x/sync/singleflight"
)

const locationCacheTTL = 30 * 24 * time.Hour

type locationService struct {
	shippingFactory *shipping.ShippingFactory
	cache           cache.RedisCacheService
	sf              singleflight.Group
}

// NewLocationService creates a focused service for retrieving administrative address hierarchies (Provinces, Districts, Wards).
func NewLocationService(
	shippingFactory *shipping.ShippingFactory,
	redisCache cache.RedisCacheService,
) LocationService {
	return &locationService{
		shippingFactory: shippingFactory,
		cache:           redisCache,
	}
}

func (s *locationService) getGHNAdapter() (*shipping.GHNAdapter, error) {
	if s.shippingFactory == nil {
		return nil, utils.NewError(utils.ErrCodeInternal, "Shipping provider factory not configured")
	}

	provider, err := s.shippingFactory.GetProvider("ghn")
	if err != nil {
		return nil, utils.NewError(utils.ErrCodeInternal, "GHN provider not configured")
	}

	ghnAdapter, ok := provider.(*shipping.GHNAdapter)
	if !ok {
		return nil, utils.NewError(utils.ErrCodeInternal, "Invalid GHN provider adapter")
	}

	return ghnAdapter, nil
}

func (s *locationService) GetProvinces(ctx context.Context) ([]v1dto.ProvinceDTO, error) {
	cacheKey := "shipping:ghn:provinces"
	var cached []v1dto.ProvinceDTO
	if s.cache != nil {
		if err := s.cache.Get(cacheKey, &cached); err == nil && len(cached) > 0 {
			return cached, nil
		}
	}

	res, err, _ := s.sf.Do(cacheKey, func() (any, error) {
		// Re-check cache inside singleflight
		if s.cache != nil {
			var c []v1dto.ProvinceDTO
			if err := s.cache.Get(cacheKey, &c); err == nil && len(c) > 0 {
				return c, nil
			}
		}

		ghnAdapter, err := s.getGHNAdapter()
		if err != nil {
			return nil, err
		}

		rawProvinces, err := ghnAdapter.GetProvinces(ctx)
		if err != nil {
			if isGHNUpstreamOutage(err) {
				logger.Log.Warn().Err(err).Msg("GHN provinces unavailable; returning fallback provinces")
				return fallbackProvinces(), nil
			}
			return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to get provinces from GHN", err)
		}

		provinces := make([]v1dto.ProvinceDTO, len(rawProvinces))
		for i, p := range rawProvinces {
			provinces[i] = v1dto.ProvinceDTO{
				ProvinceID:   p.ProvinceID,
				ProvinceName: p.ProvinceName,
				Code:         p.Code,
			}
		}

		if s.cache != nil {
			_ = s.cache.Set(cacheKey, provinces, 24*time.Hour)
		}

		return provinces, nil
	})

	if err != nil {
		return nil, err
	}

	return res.([]v1dto.ProvinceDTO), nil
}

func (s *locationService) GetDistricts(ctx context.Context, provinceID int) ([]v1dto.DistrictDTO, error) {
	cacheKey := fmt.Sprintf("shipping:ghn:districts:%d", provinceID)
	var cached []v1dto.DistrictDTO
	if s.cache != nil {
		if err := s.cache.Get(cacheKey, &cached); err == nil && len(cached) > 0 {
			return cached, nil
		}
	}

	res, err, _ := s.sf.Do(cacheKey, func() (any, error) {
		// Re-check cache inside singleflight
		if s.cache != nil {
			var c []v1dto.DistrictDTO
			if err := s.cache.Get(cacheKey, &c); err == nil && len(c) > 0 {
				return c, nil
			}
		}

		ghnAdapter, err := s.getGHNAdapter()
		if err != nil {
			return nil, err
		}

		rawDistricts, err := ghnAdapter.GetDistricts(ctx, provinceID)
		if err != nil {
			if isGHNUpstreamOutage(err) {
				logger.Log.Warn().Err(err).Int("province_id", provinceID).Msg("GHN districts unavailable; returning fallback districts")
				return s.fallbackDistricts(provinceID), nil
			}
			return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to fetch districts from GHN", err)
		}

		districts := make([]v1dto.DistrictDTO, len(rawDistricts))
		for i, d := range rawDistricts {
			districts[i] = v1dto.DistrictDTO{
				DistrictID:   d.DistrictID,
				ProvinceID:   d.ProvinceID,
				DistrictName: d.DistrictName,
				Code:         d.Code,
			}
		}

		if s.cache != nil {
			_ = s.cache.Set(cacheKey, districts, locationCacheTTL)
		}

		return districts, nil
	})

	if err != nil {
		return nil, err
	}

	return res.([]v1dto.DistrictDTO), nil
}

func (s *locationService) GetWards(ctx context.Context, districtID int) ([]v1dto.WardDTO, error) {
	cacheKey := fmt.Sprintf("shipping:ghn:wards:%d", districtID)
	var cached []v1dto.WardDTO
	if s.cache != nil {
		if err := s.cache.Get(cacheKey, &cached); err == nil && len(cached) > 0 {
			return cached, nil
		}
	}

	res, err, _ := s.sf.Do(cacheKey, func() (any, error) {
		// Re-check cache inside singleflight
		if s.cache != nil {
			var c []v1dto.WardDTO
			if err := s.cache.Get(cacheKey, &c); err == nil && len(c) > 0 {
				return c, nil
			}
		}

		ghnAdapter, err := s.getGHNAdapter()
		if err != nil {
			return nil, err
		}

		rawWards, err := ghnAdapter.GetWards(ctx, districtID)
		if err != nil {
			if isGHNUpstreamOutage(err) {
				logger.Log.Warn().Err(err).Int("district_id", districtID).Msg("GHN wards unavailable; returning fallback wards")
				return fallbackWards(districtID), nil
			}
			return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to fetch wards from GHN", err)
		}

		wards := make([]v1dto.WardDTO, len(rawWards))
		for i, w := range rawWards {
			wards[i] = v1dto.WardDTO{
				WardCode:   w.WardCode,
				DistrictID: w.DistrictID,
				WardName:   w.WardName,
			}
		}

		if s.cache != nil {
			_ = s.cache.Set(cacheKey, wards, locationCacheTTL)
		}

		return wards, nil
	})

	if err != nil {
		return nil, err
	}

	return res.([]v1dto.WardDTO), nil
}

func isGHNUpstreamOutage(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "(HTTP 5") ||
		strings.Contains(msg, "http request error") ||
		strings.Contains(msg, "context deadline exceeded")
}

//go:embed fallback_vn_locations.json
var fallbackVNLocationsRaw []byte

type vnWardRecord struct {
	Code         string `json:"Code"`
	FullName     string `json:"FullName"`
	DistrictCode string `json:"DistrictCode"`
}

type vnDistrictRecord struct {
	Code         string         `json:"Code"`
	FullName     string         `json:"FullName"`
	ProvinceCode string         `json:"ProvinceCode"`
	Ward         []vnWardRecord `json:"Ward"`
}

type vnProvinceRecord struct {
	Code     string             `json:"Code"`
	FullName string             `json:"FullName"`
	District []vnDistrictRecord `json:"District"`
}

var (
	vnFallbackOnce    sync.Once
	vnProvinces       []v1dto.ProvinceDTO
	vnDistrictsByProv map[int][]v1dto.DistrictDTO
	vnWardsByDist     map[int][]v1dto.WardDTO
)

// Common GHN province/district IDs mapped to GSO codes so cached GHN provinces
// still resolve real districts/wards when GHN Sandbox is temporarily down.
var ghnProvinceToGSO = map[int]int{
	201:  1,  // Hà Nội
	2002: 1,  // Hà Nội 02
	202:  79, // Hồ Chí Minh
	203:  48, // Đà Nẵng
	204:  74, // Bình Dương
	205:  75, // Đồng Nai
	206:  77, // Bà Rịa - Vũng Tàu
	207:  92, // Cần Thơ
	224:  31, // Hải Phòng
}

var ghnDistrictToGSO = map[int]int{
	1442: 760, // Quận 1, HCM
	1444: 770, // Quận 3, HCM
	1449: 778, // Quận 7, HCM
	1454: 765, // Bình Thạnh, HCM
	3695: 769, // Thủ Đức, HCM
	1484: 1,   // Ba Đình, HN
	1482: 2,   // Hoàn Kiếm, HN
	1526: 492, // Hải Châu, ĐN
}

func loadVNFallbackLocations() {
	vnFallbackOnce.Do(func() {
		vnDistrictsByProv = make(map[int][]v1dto.DistrictDTO)
		vnWardsByDist = make(map[int][]v1dto.WardDTO)

		var records []vnProvinceRecord
		if err := json.Unmarshal(fallbackVNLocationsRaw, &records); err != nil {
			logger.Log.Error().Err(err).Msg("Failed to parse embedded fallback_vn_locations.json")
			return
		}

		vnProvinces = make([]v1dto.ProvinceDTO, 0, len(records))
		for _, p := range records {
			provID, err := strconv.Atoi(p.Code)
			if err != nil {
				continue
			}
			vnProvinces = append(vnProvinces, v1dto.ProvinceDTO{
				ProvinceID:   provID,
				ProvinceName: p.FullName,
				Code:         p.Code,
			})

			dists := make([]v1dto.DistrictDTO, 0, len(p.District))
			for _, d := range p.District {
				distID, err := strconv.Atoi(d.Code)
				if err != nil {
					continue
				}
				dists = append(dists, v1dto.DistrictDTO{
					DistrictID:   distID,
					ProvinceID:   provID,
					DistrictName: d.FullName,
					Code:         d.Code,
				})

				wards := make([]v1dto.WardDTO, 0, len(d.Ward))
				for _, w := range d.Ward {
					wards = append(wards, v1dto.WardDTO{
						WardCode:   w.Code,
						DistrictID: distID,
						WardName:   w.FullName,
					})
				}
				vnWardsByDist[distID] = wards
			}
			vnDistrictsByProv[provID] = dists
		}
	})
}

func fallbackProvinces() []v1dto.ProvinceDTO {
	loadVNFallbackLocations()
	return vnProvinces
}

func (s *locationService) fallbackDistricts(provinceID int) []v1dto.DistrictDTO {
	loadVNFallbackLocations()
	if list, ok := vnDistrictsByProv[provinceID]; ok && len(list) > 0 {
		return list
	}
	if gsoID, ok := ghnProvinceToGSO[provinceID]; ok {
		if list, exists := vnDistrictsByProv[gsoID]; exists && len(list) > 0 {
			return list
		}
	}
	// If provinces came from cached GHN list, match by province name against all 63 GSO provinces.
	if s.cache != nil {
		var cachedProvs []v1dto.ProvinceDTO
		if err := s.cache.Get("shipping:ghn:provinces", &cachedProvs); err == nil {
			for _, cp := range cachedProvs {
				if cp.ProvinceID != provinceID {
					continue
				}
				normTarget := normalizeVNAdminName(cp.ProvinceName)
				for _, vp := range vnProvinces {
					normVP := normalizeVNAdminName(vp.ProvinceName)
					if normVP == normTarget || strings.Contains(normVP, normTarget) || strings.Contains(normTarget, normVP) {
						if list, exists := vnDistrictsByProv[vp.ProvinceID]; exists && len(list) > 0 {
							return list
						}
					}
				}
			}
		}
	}
	return []v1dto.DistrictDTO{
		{DistrictID: provinceID*10 + 1, ProvinceID: provinceID, DistrictName: "Quận/Huyện Trung Tâm", Code: "TT"},
	}
}

func normalizeVNAdminName(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	for _, prefix := range []string{"thành phố ", "tỉnh ", "tp. ", "tp "} {
		s = strings.TrimPrefix(s, prefix)
	}
	return strings.TrimSpace(s)
}

func fallbackWards(districtID int) []v1dto.WardDTO {
	loadVNFallbackLocations()
	if list, ok := vnWardsByDist[districtID]; ok && len(list) > 0 {
		return list
	}
	if gsoID, ok := ghnDistrictToGSO[districtID]; ok {
		if list, exists := vnWardsByDist[gsoID]; exists && len(list) > 0 {
			return list
		}
	}
	return []v1dto.WardDTO{
		{WardCode: fmt.Sprintf("%d01", districtID), DistrictID: districtID, WardName: "Phường/Xã Trung Tâm"},
	}
}
