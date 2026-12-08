package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

type GeoFeatureCollection struct {
	Features []struct {
		Properties struct {
			Adcode any       `json:"adcode"`
			Name   string    `json:"name"`
			Center []float64 `json:"center"` // [lon, lat]
			Level  string    `json:"level"`  // "province" | "city" | "district"
		} `json:"properties"`
	} `json:"features"`
}

type CityRecord struct {
	Province string  `json:"province"`
	City     string  `json:"city"`
	Name     string  `json:"name"`
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
}

var httpClient = &http.Client{Timeout: 10 * time.Second}

func parseAdcode(v any) int {
	switch val := v.(type) {
	case float64:
		return int(val)
	case string:
		n, _ := strconv.Atoi(val)
		return n
	default:
		return 0
	}
}

func fetchBoundary(adcode int) (*GeoFeatureCollection, error) {
	url := fmt.Sprintf("https://geo.datav.aliyun.com/areas_v3/bound/%d_full.json", adcode)
	resp, err := httpClient.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	var fc GeoFeatureCollection
	if err := json.NewDecoder(resp.Body).Decode(&fc); err != nil {
		return nil, err
	}
	return &fc, nil
}

func main() {
	fmt.Println("1/3 正在获取全国省级行政区...")
	nat, err := fetchBoundary(100000)
	if err != nil {
		fmt.Println("获取全国列表失败:", err)
		return
	}

	var result []CityRecord

	for _, prov := range nat.Features {
		p := prov.Properties
		pCode := parseAdcode(p.Adcode)
		if pCode == 0 || p.Name == "" || len(p.Center) < 2 {
			continue
		}

		// 直辖市与特别行政区：直接保留省级本身
		if strings.HasSuffix(p.Name, "市") || strings.HasSuffix(p.Name, "特别行政区") {
			result = append(result, CityRecord{
				Province: p.Name,
				City:     p.Name,
				Name:     p.Name,
				Lat:      p.Center[1],
				Lon:      p.Center[0],
			})
			continue
		}

		// 获取省/自治区下属地级单位
		fmt.Printf("2/3 正在拉取: %s ...\n", p.Name)
		provFC, err := fetchBoundary(pCode)
		if err != nil {
			continue
		}

		for _, city := range provFC.Features {
			c := city.Properties
			cCode := parseAdcode(c.Adcode)
			if cCode == 0 || c.Name == "" || len(c.Center) < 2 {
				continue
			}

			// 省直辖县级市（如仙桃市、济源市、石河子市等）
			if c.Level == "district" {
				if strings.HasSuffix(c.Name, "市") {
					result = append(result, CityRecord{
						Province: p.Name,
						City:     c.Name,
						Name:     c.Name,
						Lat:      c.Center[1],
						Lon:      c.Center[0],
					})
				}
				continue
			}

			// 添加地级市 / 自治州 / 地区 / 盟
			result = append(result, CityRecord{
				Province: p.Name,
				City:     c.Name,
				Name:     c.Name,
				Lat:      c.Center[1],
				Lon:      c.Center[0],
			})

			// 拉取地级市下属县级单位，仅保留以“市”结尾的县级市
			cityFC, err := fetchBoundary(cCode)
			if err != nil {
				continue
			}
			for _, county := range cityFC.Features {
				ct := county.Properties
				if ct.Name != "" && len(ct.Center) >= 2 && strings.HasSuffix(ct.Name, "市") {
					result = append(result, CityRecord{
						Province: p.Name,
						City:     c.Name,
						Name:     ct.Name,
						Lat:      ct.Center[1],
						Lon:      ct.Center[0],
					})
				}
			}
		}
	}

	if len(result) < 300 {
		fmt.Printf("异常：仅获取到 %d 条数据，请检查网络后重试\n", len(result))
		return
	}

	outBytes, _ := json.MarshalIndent(result, "", "  ")
	if err := os.WriteFile("cities.json", outBytes, 0644); err != nil {
		fmt.Println("写入失败:", err)
		return
	}

	fmt.Printf("3/3 生成完成！共写入 %d 条全国省/直辖市/自治区/地级市/县级市数据\n", len(result))
}
