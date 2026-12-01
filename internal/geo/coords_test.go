package geo

import (
	"math"
	"testing"
)

func TestResolveFuzzyCoordChinaFormats(t *testing.T) {
	tests := []struct {
		name        string
		countryCode string
		countryName string
		city        string
		wantCode    string
		wantCity    string
		wantLat     float64
		wantLon     float64
		wantMatched bool
	}{
		{
			name:        "metowolf qqwry Guangdong Shenzhen",
			countryCode: "CN",
			countryName: "中国",
			city:        "广东 深圳",
			wantCode:    "CN",
			wantCity:    "深圳",
			wantLat:     22.54,
			wantLon:     114.06,
			wantMatched: true,
		},
		{
			name:        "metowolf qqwry Guangzhou district",
			countryCode: "CN",
			countryName: "中国",
			city:        "广东 广州 番禺区",
			wantCode:    "CN",
			wantCity:    "广州",
			wantLat:     23.13,
			wantLon:     113.26,
			wantMatched: true,
		},
		{
			name:        "classic qqwry Zhejiang Hangzhou",
			countryCode: "CN",
			countryName: "中国",
			city:        "浙江省杭州市余杭区",
			wantCode:    "CN",
			wantCity:    "杭州",
			wantLat:     30.27,
			wantLon:     120.15,
			wantMatched: true,
		},
		{
			name:        "municipality Shanghai Qingpu",
			countryCode: "CN",
			countryName: "中国",
			city:        "上海 青浦区",
			wantCode:    "CN",
			wantCity:    "上海",
			wantLat:     31.23,
			wantLon:     121.47,
			wantMatched: true,
		},
		{
			name:        "English city name Chengdu",
			countryCode: "CN",
			countryName: "China",
			city:        "Chengdu",
			wantCode:    "CN",
			wantCity:    "成都",
			wantLat:     30.67,
			wantLon:     104.07,
			wantMatched: true,
		},
		{
			name:        "Inner Mongolia IDC hub Ulanqab",
			countryCode: "CN",
			countryName: "中国",
			city:        "内蒙古 乌兰察布",
			wantCode:    "CN",
			wantCity:    "乌兰察布",
			wantLat:     40.99,
			wantLon:     113.13,
			wantMatched: true,
		},
		{
			name:        "small county falls back to province center",
			countryCode: "CN",
			countryName: "中国",
			city:        "山东 滕州",
			wantCode:    "CN",
			wantCity:    "济南",
			wantLat:     36.65,
			wantLon:     117.12,
			wantMatched: true,
		},
		{
			name:        "disambiguate Taizhou Zhejiang vs Jiangsu",
			countryCode: "CN",
			countryName: "中国",
			city:        "江苏 泰州",
			wantCode:    "CN",
			wantCity:    "泰州",
			wantLat:     32.46,
			wantLon:     119.92,
			wantMatched: true,
		},
		{
			name:        "Hong Kong",
			countryCode: "HK",
			countryName: "香港",
			city:        "香港",
			wantCode:    "HK",
			wantCity:    "香港",
			wantLat:     22.32,
			wantLon:     114.17,
			wantMatched: true,
		},
		{
			name:        "Japan Tokyo",
			countryCode: "JP",
			countryName: "日本",
			city:        "Tokyo",
			wantCode:    "JP",
			wantCity:    "东京",
			wantLat:     35.69,
			wantLon:     139.69,
			wantMatched: true,
		},
		{
			name:        "US San Jose",
			countryCode: "US",
			countryName: "美国",
			city:        "San Jose",
			wantCode:    "US",
			wantCity:    "圣何塞",
			wantLat:     37.34,
			wantLon:     -121.89,
			wantMatched: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ResolveFuzzyCoord(tc.countryCode, tc.countryName, tc.city)
			if !got.OK {
				t.Fatalf("expected OK=true, got %+v", got)
			}
			if got.RegionCode != tc.wantCode {
				t.Errorf("RegionCode = %q, want %q", got.RegionCode, tc.wantCode)
			}
			if got.ShortCity != tc.wantCity {
				t.Errorf("ShortCity = %q, want %q", got.ShortCity, tc.wantCity)
			}
			if got.CityMatched != tc.wantMatched {
				t.Errorf("CityMatched = %v, want %v", got.CityMatched, tc.wantMatched)
			}
			if math.Abs(got.Latitude-tc.wantLat) > 0.05 || math.Abs(got.Longitude-tc.wantLon) > 0.05 {
				t.Errorf("coords = (%.2f, %.2f), want (%.2f, %.2f)", got.Latitude, got.Longitude, tc.wantLat, tc.wantLon)
			}
		})
	}
}

func TestIsCoarseOrDefaultNodeGeo(t *testing.T) {
	if !IsCoarseOrDefaultNodeGeo("", "", 0, 0) {
		t.Error("zero coords should be coarse")
	}
	if !IsCoarseOrDefaultNodeGeo("CN", "中国", 31.23, 121.47) {
		t.Error("generic 中国 label should be coarse")
	}
	if !IsCoarseOrDefaultNodeGeo("CN", "中国大陆", 35.80, 116.40) {
		t.Error("legacy CN preset should be coarse")
	}
	if IsCoarseOrDefaultNodeGeo("CN", "广东 深圳", 22.54, 114.06) {
		t.Error("city-level Shenzhen coords should NOT be coarse")
	}
	if IsCoarseOrDefaultNodeGeo("HK", "香港机房", 22.32, 114.17) {
		t.Error("explicit HK custom label should NOT be coarse")
	}
}
