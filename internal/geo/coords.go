package geo

import (
	"math"
	"strings"
)

// FuzzyCoordResult describes a fuzzy geographic location resolved offline
// from GeoIP / QQWry country, province, and city fields.
type FuzzyCoordResult struct {
	Latitude    float64
	Longitude   float64
	RegionCode  string
	RegionName  string
	ShortCity   string
	CityMatched bool
	OK          bool
}

type cityCoordEntry struct {
	name     string
	province string // empty for direct-administered municipalities or special regions
	lat      float64
	lon      float64
	aliases  []string
}

type provinceCoordEntry struct {
	name    string
	capital string
	lat     float64
	lon     float64
	aliases []string
}

type overseasCityEntry struct {
	countryCode string
	name        string
	lat         float64
	lon         float64
	aliases     []string
}

var chinaMunicipalities = map[string]cityCoordEntry{
	"北京": {name: "北京", lat: 39.90, lon: 116.41, aliases: []string{"北京市", "beijing", "peking"}},
	"上海": {name: "上海", lat: 31.23, lon: 121.47, aliases: []string{"上海市", "shanghai"}},
	"天津": {name: "天津", lat: 39.13, lon: 117.20, aliases: []string{"天津市", "tianjin"}},
	"重庆": {name: "重庆", lat: 29.56, lon: 106.55, aliases: []string{"重庆市", "chongqing"}},
}

var chinaProvinces = []provinceCoordEntry{
	{name: "北京", capital: "北京", lat: 39.90, lon: 116.41, aliases: []string{"北京市", "beijing"}},
	{name: "上海", capital: "上海", lat: 31.23, lon: 121.47, aliases: []string{"上海市", "shanghai"}},
	{name: "天津", capital: "天津", lat: 39.13, lon: 117.20, aliases: []string{"天津市", "tianjin"}},
	{name: "重庆", capital: "重庆", lat: 29.56, lon: 106.55, aliases: []string{"重庆市", "chongqing"}},
	{name: "广东", capital: "广州", lat: 23.13, lon: 113.26, aliases: []string{"广东省", "guangdong"}},
	{name: "浙江", capital: "杭州", lat: 30.27, lon: 120.15, aliases: []string{"浙江省", "zhejiang"}},
	{name: "江苏", capital: "南京", lat: 32.06, lon: 118.80, aliases: []string{"江苏省", "jiangsu"}},
	{name: "四川", capital: "成都", lat: 30.67, lon: 104.07, aliases: []string{"四川省", "sichuan"}},
	{name: "湖北", capital: "武汉", lat: 30.59, lon: 114.31, aliases: []string{"湖北省", "hubei"}},
	{name: "陕西", capital: "西安", lat: 34.34, lon: 108.94, aliases: []string{"陕西省", "shaanxi"}},
	{name: "山东", capital: "济南", lat: 36.65, lon: 117.12, aliases: []string{"山东省", "shandong"}},
	{name: "河南", capital: "郑州", lat: 34.75, lon: 113.62, aliases: []string{"河南省", "henan"}},
	{name: "湖南", capital: "长沙", lat: 28.23, lon: 112.94, aliases: []string{"湖南省", "hunan"}},
	{name: "安徽", capital: "合肥", lat: 31.82, lon: 117.23, aliases: []string{"安徽省", "anhui"}},
	{name: "福建", capital: "福州", lat: 26.07, lon: 119.30, aliases: []string{"福建省", "fujian"}},
	{name: "江西", capital: "南昌", lat: 28.68, lon: 115.86, aliases: []string{"江西省", "jiangxi"}},
	{name: "河北", capital: "石家庄", lat: 38.04, lon: 114.51, aliases: []string{"河北省", "hebei"}},
	{name: "山西", capital: "太原", lat: 37.87, lon: 112.55, aliases: []string{"山西省", "shanxi"}},
	{name: "辽宁", capital: "沈阳", lat: 41.80, lon: 123.43, aliases: []string{"辽宁省", "liaoning"}},
	{name: "吉林", capital: "长春", lat: 43.82, lon: 125.32, aliases: []string{"吉林省", "jilin"}},
	{name: "黑龙江", capital: "哈尔滨", lat: 45.80, lon: 126.53, aliases: []string{"黑龙江省", "heilongjiang"}},
	{name: "内蒙古", capital: "呼和浩特", lat: 40.84, lon: 111.75, aliases: []string{"内蒙古自治区", "inner mongolia", "neimenggu"}},
	{name: "广西", capital: "南宁", lat: 22.82, lon: 108.37, aliases: []string{"广西壮族自治区", "guangxi"}},
	{name: "海南", capital: "海口", lat: 20.04, lon: 110.20, aliases: []string{"海南省", "hainan"}},
	{name: "云南", capital: "昆明", lat: 25.04, lon: 102.71, aliases: []string{"云南省", "yunnan"}},
	{name: "贵州", capital: "贵阳", lat: 26.65, lon: 106.63, aliases: []string{"贵州省", "guizhou"}},
	{name: "甘肃", capital: "兰州", lat: 36.06, lon: 103.83, aliases: []string{"甘肃省", "gansu"}},
	{name: "青海", capital: "西宁", lat: 36.62, lon: 101.78, aliases: []string{"青海省", "qinghai"}},
	{name: "宁夏", capital: "银川", lat: 38.49, lon: 106.23, aliases: []string{"宁夏回族自治区", "ningxia"}},
	{name: "新疆", capital: "乌鲁木齐", lat: 43.83, lon: 87.62, aliases: []string{"新疆维吾尔自治区", "xinjiang"}},
	{name: "西藏", capital: "拉萨", lat: 29.65, lon: 91.17, aliases: []string{"西藏自治区", "tibet", "xizang"}},
}

// chinaCities covers all major mainland China prefecture-level cities and IDC hubs.
// Coordinates are intentionally rounded to 0.01 degree (~1 km fuzzy city centers).
var chinaCities = []cityCoordEntry{
	// Municipalities
	{name: "北京", lat: 39.90, lon: 116.41, aliases: []string{"beijing", "peking"}},
	{name: "上海", lat: 31.23, lon: 121.47, aliases: []string{"shanghai"}},
	{name: "天津", lat: 39.13, lon: 117.20, aliases: []string{"tianjin"}},
	{name: "重庆", lat: 29.56, lon: 106.55, aliases: []string{"chongqing"}},

	// Guangdong
	{name: "广州", province: "广东", lat: 23.13, lon: 113.26, aliases: []string{"guangzhou", "canton"}},
	{name: "深圳", province: "广东", lat: 22.54, lon: 114.06, aliases: []string{"shenzhen"}},
	{name: "东莞", province: "广东", lat: 23.02, lon: 113.75, aliases: []string{"dongguan"}},
	{name: "佛山", province: "广东", lat: 23.02, lon: 113.12, aliases: []string{"foshan"}},
	{name: "珠海", province: "广东", lat: 22.27, lon: 113.58, aliases: []string{"zhuhai"}},
	{name: "中山", province: "广东", lat: 22.52, lon: 113.39, aliases: []string{"zhongshan"}},
	{name: "惠州", province: "广东", lat: 23.11, lon: 114.42, aliases: []string{"huizhou"}},
	{name: "汕头", province: "广东", lat: 23.35, lon: 116.68, aliases: []string{"shantou"}},
	{name: "江门", province: "广东", lat: 22.58, lon: 113.08, aliases: []string{"jiangmen"}},
	{name: "湛江", province: "广东", lat: 21.27, lon: 110.36, aliases: []string{"zhanjiang"}},
	{name: "茂名", province: "广东", lat: 21.66, lon: 110.93, aliases: []string{"maoming"}},
	{name: "肇庆", province: "广东", lat: 23.05, lon: 112.47, aliases: []string{"zhaoqing"}},
	{name: "清远", province: "广东", lat: 23.68, lon: 113.06, aliases: []string{"qingyuan"}},
	{name: "揭阳", province: "广东", lat: 23.55, lon: 116.37, aliases: []string{"jieyang"}},
	{name: "潮州", province: "广东", lat: 23.66, lon: 116.62, aliases: []string{"chaozhou"}},
	{name: "梅州", province: "广东", lat: 24.29, lon: 116.12, aliases: []string{"meizhou"}},
	{name: "韶关", province: "广东", lat: 24.81, lon: 113.60, aliases: []string{"shaoguan"}},
	{name: "河源", province: "广东", lat: 23.74, lon: 114.70, aliases: []string{"heyuan"}},
	{name: "阳江", province: "广东", lat: 21.86, lon: 111.98, aliases: []string{"yangjiang"}},
	{name: "汕尾", province: "广东", lat: 22.79, lon: 115.38, aliases: []string{"shanwei"}},
	{name: "云浮", province: "广东", lat: 22.92, lon: 112.04, aliases: []string{"yunfu"}},

	// Zhejiang
	{name: "杭州", province: "浙江", lat: 30.27, lon: 120.15, aliases: []string{"hangzhou"}},
	{name: "宁波", province: "浙江", lat: 29.87, lon: 121.54, aliases: []string{"ningbo"}},
	{name: "温州", province: "浙江", lat: 28.00, lon: 120.70, aliases: []string{"wenzhou"}},
	{name: "嘉兴", province: "浙江", lat: 30.75, lon: 120.76, aliases: []string{"jiaxing"}},
	{name: "湖州", province: "浙江", lat: 30.89, lon: 120.09, aliases: []string{"huzhou"}},
	{name: "绍兴", province: "浙江", lat: 30.03, lon: 120.58, aliases: []string{"shaoxing"}},
	{name: "金华", province: "浙江", lat: 29.08, lon: 119.65, aliases: []string{"jinhua", "义乌"}},
	{name: "衢州", province: "浙江", lat: 28.97, lon: 118.86, aliases: []string{"quzhou"}},
	{name: "舟山", province: "浙江", lat: 30.02, lon: 122.21, aliases: []string{"zhoushan"}},
	{name: "台州", province: "浙江", lat: 28.66, lon: 121.42, aliases: []string{"taizhou"}},
	{name: "丽水", province: "浙江", lat: 28.47, lon: 119.92, aliases: []string{"lishui"}},

	// Jiangsu
	{name: "南京", province: "江苏", lat: 32.06, lon: 118.80, aliases: []string{"nanjing"}},
	{name: "苏州", province: "江苏", lat: 31.30, lon: 120.58, aliases: []string{"suzhou", "昆山"}},
	{name: "无锡", province: "江苏", lat: 31.49, lon: 120.31, aliases: []string{"wuxi", "江阴"}},
	{name: "常州", province: "江苏", lat: 31.81, lon: 119.97, aliases: []string{"changzhou"}},
	{name: "南通", province: "江苏", lat: 31.98, lon: 120.89, aliases: []string{"nantong"}},
	{name: "徐州", province: "江苏", lat: 34.21, lon: 117.28, aliases: []string{"xuzhou"}},
	{name: "扬州", province: "江苏", lat: 32.39, lon: 119.41, aliases: []string{"yangzhou"}},
	{name: "镇江", province: "江苏", lat: 32.19, lon: 119.43, aliases: []string{"zhenjiang"}},
	{name: "盐城", province: "江苏", lat: 33.35, lon: 120.16, aliases: []string{"yancheng"}},
	{name: "淮安", province: "江苏", lat: 33.61, lon: 119.02, aliases: []string{"huaian"}},
	{name: "连云港", province: "江苏", lat: 34.60, lon: 119.22, aliases: []string{"lianyungang"}},
	{name: "泰州", province: "江苏", lat: 32.46, lon: 119.92, aliases: []string{"taizhou_js"}},
	{name: "宿迁", province: "江苏", lat: 33.96, lon: 118.28, aliases: []string{"suqian"}},

	// Sichuan
	{name: "成都", province: "四川", lat: 30.67, lon: 104.07, aliases: []string{"chengdu"}},
	{name: "绵阳", province: "四川", lat: 31.47, lon: 104.68, aliases: []string{"mianyang"}},
	{name: "德阳", province: "四川", lat: 31.13, lon: 104.40, aliases: []string{"deyang"}},
	{name: "宜宾", province: "四川", lat: 28.75, lon: 104.64, aliases: []string{"yibin"}},
	{name: "泸州", province: "四川", lat: 28.87, lon: 105.44, aliases: []string{"luzhou"}},
	{name: "南充", province: "四川", lat: 30.84, lon: 106.11, aliases: []string{"nanchong"}},
	{name: "乐山", province: "四川", lat: 29.55, lon: 103.77, aliases: []string{"leshan"}},
	{name: "达州", province: "四川", lat: 31.21, lon: 107.47, aliases: []string{"dazhou"}},
	{name: "眉山", province: "四川", lat: 30.08, lon: 103.85, aliases: []string{"meishan"}},
	{name: "自贡", province: "四川", lat: 29.34, lon: 104.78, aliases: []string{"zigong"}},
	{name: "内江", province: "四川", lat: 29.58, lon: 105.06, aliases: []string{"neijiang"}},
	{name: "攀枝花", province: "四川", lat: 26.58, lon: 101.72, aliases: []string{"panzhihua"}},

	// Hubei
	{name: "武汉", province: "湖北", lat: 30.59, lon: 114.31, aliases: []string{"wuhan"}},
	{name: "宜昌", province: "湖北", lat: 30.69, lon: 111.29, aliases: []string{"yichang"}},
	{name: "襄阳", province: "湖北", lat: 32.01, lon: 112.12, aliases: []string{"xiangyang"}},
	{name: "荆州", province: "湖北", lat: 30.34, lon: 112.24, aliases: []string{"jingzhou"}},
	{name: "十堰", province: "湖北", lat: 32.63, lon: 110.80, aliases: []string{"shiyan"}},
	{name: "黄石", province: "湖北", lat: 30.20, lon: 115.04, aliases: []string{"huangshi"}},
	{name: "孝感", province: "湖北", lat: 30.92, lon: 113.92, aliases: []string{"xiaogan"}},
	{name: "黄冈", province: "湖北", lat: 30.45, lon: 114.87, aliases: []string{"huanggang"}},
	{name: "咸宁", province: "湖北", lat: 29.84, lon: 114.32, aliases: []string{"xianning"}},
	{name: "荆门", province: "湖北", lat: 31.04, lon: 112.20, aliases: []string{"jingmen"}},
	{name: "鄂州", province: "湖北", lat: 30.39, lon: 114.89, aliases: []string{"ezhou"}},
	{name: "恩施", province: "湖北", lat: 30.27, lon: 109.49, aliases: []string{"enshi"}},

	// Shaanxi
	{name: "西安", province: "陕西", lat: 34.34, lon: 108.94, aliases: []string{"xian", "xi'an"}},
	{name: "咸阳", province: "陕西", lat: 34.33, lon: 108.71, aliases: []string{"xianyang"}},
	{name: "宝鸡", province: "陕西", lat: 34.36, lon: 107.24, aliases: []string{"baoji"}},
	{name: "渭南", province: "陕西", lat: 34.50, lon: 109.51, aliases: []string{"weinan"}},
	{name: "榆林", province: "陕西", lat: 38.29, lon: 109.73, aliases: []string{"yulin"}},
	{name: "延安", province: "陕西", lat: 36.59, lon: 109.49, aliases: []string{"yanan"}},
	{name: "汉中", province: "陕西", lat: 33.07, lon: 107.02, aliases: []string{"hanzhong"}},
	{name: "安康", province: "陕西", lat: 32.68, lon: 109.03, aliases: []string{"ankang"}},

	// Shandong
	{name: "济南", province: "山东", lat: 36.65, lon: 117.12, aliases: []string{"jinan"}},
	{name: "青岛", province: "山东", lat: 36.07, lon: 120.38, aliases: []string{"qingdao"}},
	{name: "烟台", province: "山东", lat: 37.46, lon: 121.45, aliases: []string{"yantai"}},
	{name: "潍坊", province: "山东", lat: 36.71, lon: 119.16, aliases: []string{"weifang"}},
	{name: "临沂", province: "山东", lat: 35.10, lon: 118.36, aliases: []string{"linyi"}},
	{name: "淄博", province: "山东", lat: 36.81, lon: 118.05, aliases: []string{"zibo"}},
	{name: "济宁", province: "山东", lat: 35.41, lon: 116.59, aliases: []string{"jining"}},
	{name: "威海", province: "山东", lat: 37.51, lon: 122.12, aliases: []string{"weihai"}},
	{name: "泰安", province: "山东", lat: 36.20, lon: 117.09, aliases: []string{"taian"}},
	{name: "日照", province: "山东", lat: 35.42, lon: 119.53, aliases: []string{"rizhao"}},
	{name: "东营", province: "山东", lat: 37.43, lon: 118.67, aliases: []string{"dongying"}},
	{name: "德州", province: "山东", lat: 37.43, lon: 116.36, aliases: []string{"dezhou"}},
	{name: "聊城", province: "山东", lat: 36.46, lon: 115.99, aliases: []string{"liaocheng"}},
	{name: "滨州", province: "山东", lat: 37.38, lon: 117.97, aliases: []string{"binzhou"}},
	{name: "菏泽", province: "山东", lat: 35.23, lon: 115.48, aliases: []string{"heze"}},
	{name: "枣庄", province: "山东", lat: 34.81, lon: 117.32, aliases: []string{"zaozhuang"}},

	// Henan
	{name: "郑州", province: "河南", lat: 34.75, lon: 113.62, aliases: []string{"zhengzhou"}},
	{name: "洛阳", province: "河南", lat: 34.62, lon: 112.45, aliases: []string{"luoyang"}},
	{name: "开封", province: "河南", lat: 34.80, lon: 114.31, aliases: []string{"kaifeng"}},
	{name: "南阳", province: "河南", lat: 32.99, lon: 112.53, aliases: []string{"nanyang"}},
	{name: "新乡", province: "河南", lat: 35.30, lon: 113.93, aliases: []string{"xinxiang"}},
	{name: "安阳", province: "河南", lat: 36.10, lon: 114.39, aliases: []string{"anyang"}},
	{name: "许昌", province: "河南", lat: 34.04, lon: 113.85, aliases: []string{"xuchang"}},
	{name: "焦作", province: "河南", lat: 35.22, lon: 113.24, aliases: []string{"jiaozuo"}},
	{name: "平顶山", province: "河南", lat: 33.77, lon: 113.19, aliases: []string{"pingdingshan"}},
	{name: "商丘", province: "河南", lat: 34.41, lon: 115.66, aliases: []string{"shangqiu"}},
	{name: "信阳", province: "河南", lat: 32.15, lon: 114.09, aliases: []string{"xinyang"}},
	{name: "周口", province: "河南", lat: 33.63, lon: 114.70, aliases: []string{"zhoukou"}},
	{name: "驻马店", province: "河南", lat: 33.01, lon: 114.02, aliases: []string{"zhumadian"}},

	// Hunan
	{name: "长沙", province: "湖南", lat: 28.23, lon: 112.94, aliases: []string{"changsha"}},
	{name: "株洲", province: "湖南", lat: 27.83, lon: 113.13, aliases: []string{"zhuzhou"}},
	{name: "湘潭", province: "湖南", lat: 27.83, lon: 112.94, aliases: []string{"xiangtan"}},
	{name: "衡阳", province: "湖南", lat: 26.89, lon: 112.57, aliases: []string{"hengyang"}},
	{name: "岳阳", province: "湖南", lat: 29.36, lon: 113.13, aliases: []string{"yueyang"}},
	{name: "常德", province: "湖南", lat: 29.03, lon: 111.70, aliases: []string{"changde"}},
	{name: "郴州", province: "湖南", lat: 25.77, lon: 113.01, aliases: []string{"chenzhou"}},
	{name: "邵阳", province: "湖南", lat: 27.24, lon: 111.47, aliases: []string{"shaoyang"}},
	{name: "益阳", province: "湖南", lat: 28.55, lon: 112.36, aliases: []string{"yiyang"}},
	{name: "永州", province: "湖南", lat: 26.42, lon: 111.61, aliases: []string{"yongzhou"}},
	{name: "怀化", province: "湖南", lat: 27.57, lon: 110.00, aliases: []string{"huaihua"}},
	{name: "张家界", province: "湖南", lat: 29.12, lon: 110.48, aliases: []string{"zhangjiajie"}},
	{name: "娄底", province: "湖南", lat: 27.70, lon: 112.00, aliases: []string{"loudi"}},

	// Anhui
	{name: "合肥", province: "安徽", lat: 31.82, lon: 117.23, aliases: []string{"hefei"}},
	{name: "芜湖", province: "安徽", lat: 31.35, lon: 118.43, aliases: []string{"wuhu"}},
	{name: "蚌埠", province: "安徽", lat: 32.92, lon: 117.39, aliases: []string{"bengbu"}},
	{name: "马鞍山", province: "安徽", lat: 31.67, lon: 118.51, aliases: []string{"maanshan"}},
	{name: "安庆", province: "安徽", lat: 30.54, lon: 117.06, aliases: []string{"anqing"}},
	{name: "滁州", province: "安徽", lat: 32.30, lon: 118.32, aliases: []string{"chuzhou"}},
	{name: "阜阳", province: "安徽", lat: 32.89, lon: 115.81, aliases: []string{"fuyang"}},
	{name: "宿州", province: "安徽", lat: 33.65, lon: 116.96, aliases: []string{"suzhou_ah"}},
	{name: "六安", province: "安徽", lat: 31.74, lon: 116.52, aliases: []string{"luan"}},
	{name: "黄山", province: "安徽", lat: 29.71, lon: 118.34, aliases: []string{"huangshan"}},
	{name: "淮南", province: "安徽", lat: 32.63, lon: 117.00, aliases: []string{"huainan"}},
	{name: "淮北", province: "安徽", lat: 33.96, lon: 116.80, aliases: []string{"huaibei"}},
	{name: "铜陵", province: "安徽", lat: 30.95, lon: 117.81, aliases: []string{"tongling"}},
	{name: "亳州", province: "安徽", lat: 33.84, lon: 115.78, aliases: []string{"bozhou"}},
	{name: "宣城", province: "安徽", lat: 30.94, lon: 118.76, aliases: []string{"xuancheng"}},

	// Fujian
	{name: "福州", province: "福建", lat: 26.07, lon: 119.30, aliases: []string{"fuzhou"}},
	{name: "厦门", province: "福建", lat: 24.48, lon: 118.09, aliases: []string{"xiamen", "amoy"}},
	{name: "泉州", province: "福建", lat: 24.87, lon: 118.68, aliases: []string{"quanzhou", "晋江"}},
	{name: "漳州", province: "福建", lat: 24.51, lon: 117.65, aliases: []string{"zhangzhou"}},
	{name: "莆田", province: "福建", lat: 25.45, lon: 119.01, aliases: []string{"putian"}},
	{name: "龙岩", province: "福建", lat: 25.08, lon: 117.02, aliases: []string{"longyan"}},
	{name: "三明", province: "福建", lat: 26.26, lon: 117.64, aliases: []string{"sanming"}},
	{name: "南平", province: "福建", lat: 26.64, lon: 118.18, aliases: []string{"nanping"}},
	{name: "宁德", province: "福建", lat: 26.67, lon: 119.55, aliases: []string{"ningde"}},

	// Jiangxi
	{name: "南昌", province: "江西", lat: 28.68, lon: 115.86, aliases: []string{"nanchang"}},
	{name: "赣州", province: "江西", lat: 25.83, lon: 114.93, aliases: []string{"ganzhou"}},
	{name: "九江", province: "江西", lat: 29.71, lon: 116.00, aliases: []string{"jiujiang"}},
	{name: "上饶", province: "江西", lat: 28.45, lon: 117.94, aliases: []string{"shangrao"}},
	{name: "宜春", province: "江西", lat: 27.81, lon: 114.42, aliases: []string{"yichun"}},
	{name: "吉安", province: "江西", lat: 27.11, lon: 114.99, aliases: []string{"jian"}},
	{name: "抚州", province: "江西", lat: 27.95, lon: 116.36, aliases: []string{"fuzhou_jx"}},
	{name: "景德镇", province: "江西", lat: 29.27, lon: 117.18, aliases: []string{"jingdezhen"}},
	{name: "萍乡", province: "江西", lat: 27.62, lon: 113.85, aliases: []string{"pingxiang"}},
	{name: "新余", province: "江西", lat: 27.82, lon: 114.92, aliases: []string{"xinyu"}},
	{name: "鹰潭", province: "江西", lat: 28.26, lon: 117.07, aliases: []string{"yingtan"}},

	// Hebei (including Beijing-adjacent IDC hubs)
	{name: "石家庄", province: "河北", lat: 38.04, lon: 114.51, aliases: []string{"shijiazhuang"}},
	{name: "唐山", province: "河北", lat: 39.63, lon: 118.18, aliases: []string{"tangshan"}},
	{name: "廊坊", province: "河北", lat: 39.54, lon: 116.68, aliases: []string{"langfang", "固安", "三河", "燕郊"}},
	{name: "保定", province: "河北", lat: 38.87, lon: 115.46, aliases: []string{"baoding"}},
	{name: "张家口", province: "河北", lat: 40.77, lon: 114.88, aliases: []string{"zhangjiakou", "张北", "怀来"}},
	{name: "秦皇岛", province: "河北", lat: 39.94, lon: 119.60, aliases: []string{"qinhuangdao"}},
	{name: "邯郸", province: "河北", lat: 36.63, lon: 114.54, aliases: []string{"handan"}},
	{name: "沧州", province: "河北", lat: 38.30, lon: 116.84, aliases: []string{"cangzhou"}},
	{name: "邢台", province: "河北", lat: 37.07, lon: 114.50, aliases: []string{"xingtai"}},
	{name: "承德", province: "河北", lat: 40.95, lon: 117.96, aliases: []string{"chengde"}},
	{name: "衡水", province: "河北", lat: 37.74, lon: 115.67, aliases: []string{"hengshui"}},

	// Shanxi
	{name: "太原", province: "山西", lat: 37.87, lon: 112.55, aliases: []string{"taiyuan"}},
	{name: "大同", province: "山西", lat: 40.08, lon: 113.30, aliases: []string{"datong"}},
	{name: "运城", province: "山西", lat: 35.03, lon: 111.01, aliases: []string{"yuncheng"}},
	{name: "长治", province: "山西", lat: 36.20, lon: 113.12, aliases: []string{"changzhi"}},
	{name: "晋中", province: "山西", lat: 37.69, lon: 112.75, aliases: []string{"jinzhong"}},
	{name: "临汾", province: "山西", lat: 36.09, lon: 111.52, aliases: []string{"linfen"}},
	{name: "晋城", province: "山西", lat: 35.49, lon: 112.85, aliases: []string{"jincheng"}},
	{name: "阳泉", province: "山西", lat: 37.86, lon: 113.58, aliases: []string{"yangquan"}},
	{name: "朔州", province: "山西", lat: 39.33, lon: 112.43, aliases: []string{"shuozhou"}},
	{name: "忻州", province: "山西", lat: 38.42, lon: 112.73, aliases: []string{"xinzhou"}},
	{name: "吕梁", province: "山西", lat: 37.52, lon: 111.14, aliases: []string{"lvliang"}},

	// Liaoning
	{name: "沈阳", province: "辽宁", lat: 41.80, lon: 123.43, aliases: []string{"shenyang"}},
	{name: "大连", province: "辽宁", lat: 38.91, lon: 121.61, aliases: []string{"dalian"}},
	{name: "鞍山", province: "辽宁", lat: 41.11, lon: 122.99, aliases: []string{"anshan"}},
	{name: "锦州", province: "辽宁", lat: 41.11, lon: 121.13, aliases: []string{"jinzhou"}},
	{name: "丹东", province: "辽宁", lat: 40.00, lon: 124.35, aliases: []string{"dandong"}},
	{name: "营口", province: "辽宁", lat: 40.67, lon: 122.24, aliases: []string{"yingkou"}},
	{name: "抚顺", province: "辽宁", lat: 41.88, lon: 123.96, aliases: []string{"fushun"}},
	{name: "盘锦", province: "辽宁", lat: 41.12, lon: 122.07, aliases: []string{"panjin"}},
	{name: "葫芦岛", province: "辽宁", lat: 40.71, lon: 120.84, aliases: []string{"huludao"}},
	{name: "本溪", province: "辽宁", lat: 41.29, lon: 123.77, aliases: []string{"benxi"}},
	{name: "辽阳", province: "辽宁", lat: 41.27, lon: 123.24, aliases: []string{"liaoyang"}},

	// Jilin
	{name: "长春", province: "吉林", lat: 43.82, lon: 125.32, aliases: []string{"changchun"}},
	{name: "吉林", province: "吉林", lat: 43.84, lon: 126.55, aliases: []string{"jilin city", "吉林市"}},
	{name: "延边", province: "吉林", lat: 42.89, lon: 129.51, aliases: []string{"yanbian", "延吉"}},
	{name: "四平", province: "吉林", lat: 43.17, lon: 124.35, aliases: []string{"siping"}},
	{name: "通化", province: "吉林", lat: 41.73, lon: 125.94, aliases: []string{"tonghua"}},
	{name: "松原", province: "吉林", lat: 45.14, lon: 124.83, aliases: []string{"songyuan"}},

	// Heilongjiang
	{name: "哈尔滨", province: "黑龙江", lat: 45.80, lon: 126.53, aliases: []string{"harbin"}},
	{name: "大庆", province: "黑龙江", lat: 46.59, lon: 125.10, aliases: []string{"daqing"}},
	{name: "齐齐哈尔", province: "黑龙江", lat: 47.35, lon: 123.92, aliases: []string{"qiqihar"}},
	{name: "牡丹江", province: "黑龙江", lat: 44.55, lon: 129.63, aliases: []string{"mudanjiang"}},
	{name: "佳木斯", province: "黑龙江", lat: 46.80, lon: 130.32, aliases: []string{"jiamusi"}},
	{name: "绥化", province: "黑龙江", lat: 46.65, lon: 126.97, aliases: []string{"suihua"}},

	// Inner Mongolia (including major cloud IDC hubs)
	{name: "呼和浩特", province: "内蒙古", lat: 40.84, lon: 111.75, aliases: []string{"hohhot", "huhehaote"}},
	{name: "包头", province: "内蒙古", lat: 40.66, lon: 109.84, aliases: []string{"baotou"}},
	{name: "乌兰察布", province: "内蒙古", lat: 40.99, lon: 113.13, aliases: []string{"ulanqab", "wulanchabu"}},
	{name: "赤峰", province: "内蒙古", lat: 42.26, lon: 118.89, aliases: []string{"chifeng"}},
	{name: "鄂尔多斯", province: "内蒙古", lat: 39.61, lon: 109.78, aliases: []string{"ordos", "eerduosi"}},
	{name: "通辽", province: "内蒙古", lat: 43.65, lon: 122.24, aliases: []string{"tongliao"}},
	{name: "呼伦贝尔", province: "内蒙古", lat: 49.21, lon: 119.77, aliases: []string{"hulunbuir"}},
	{name: "巴彦淖尔", province: "内蒙古", lat: 40.74, lon: 107.39, aliases: []string{"bayannur"}},

	// Guangxi
	{name: "南宁", province: "广西", lat: 22.82, lon: 108.37, aliases: []string{"nanning"}},
	{name: "柳州", province: "广西", lat: 24.33, lon: 109.43, aliases: []string{"liuzhou"}},
	{name: "桂林", province: "广西", lat: 25.27, lon: 110.29, aliases: []string{"guilin"}},
	{name: "北海", province: "广西", lat: 21.48, lon: 109.12, aliases: []string{"beihai"}},
	{name: "玉林", province: "广西", lat: 22.65, lon: 110.18, aliases: []string{"yulin_gx"}},
	{name: "梧州", province: "广西", lat: 23.48, lon: 111.28, aliases: []string{"wuzhou"}},
	{name: "钦州", province: "广西", lat: 21.98, lon: 108.65, aliases: []string{"qinzhou"}},
	{name: "贵港", province: "广西", lat: 23.11, lon: 109.60, aliases: []string{"guigang"}},
	{name: "防城港", province: "广西", lat: 21.69, lon: 108.35, aliases: []string{"fangchenggang"}},

	// Hainan
	{name: "海口", province: "海南", lat: 20.04, lon: 110.20, aliases: []string{"haikou"}},
	{name: "三亚", province: "海南", lat: 18.25, lon: 109.51, aliases: []string{"sanya"}},
	{name: "儋州", province: "海南", lat: 19.52, lon: 109.58, aliases: []string{"danzhou"}},

	// Yunnan
	{name: "昆明", province: "云南", lat: 25.04, lon: 102.71, aliases: []string{"kunming"}},
	{name: "大理", province: "云南", lat: 25.61, lon: 100.27, aliases: []string{"dali"}},
	{name: "丽江", province: "云南", lat: 26.86, lon: 100.23, aliases: []string{"lijiang"}},
	{name: "曲靖", province: "云南", lat: 25.49, lon: 103.80, aliases: []string{"qujing"}},
	{name: "玉溪", province: "云南", lat: 24.35, lon: 102.55, aliases: []string{"yuxi"}},
	{name: "红河", province: "云南", lat: 23.36, lon: 103.38, aliases: []string{"honghe"}},
	{name: "西双版纳", province: "云南", lat: 22.01, lon: 100.80, aliases: []string{"xishuangbanna"}},

	// Guizhou (including Gui'an IDC hub)
	{name: "贵阳", province: "贵州", lat: 26.65, lon: 106.63, aliases: []string{"guiyang", "贵安"}},
	{name: "遵义", province: "贵州", lat: 27.73, lon: 106.93, aliases: []string{"zunyi"}},
	{name: "六盘水", province: "贵州", lat: 26.59, lon: 104.83, aliases: []string{"liupanshui"}},
	{name: "安顺", province: "贵州", lat: 26.25, lon: 105.95, aliases: []string{"anshun"}},
	{name: "毕节", province: "贵州", lat: 27.30, lon: 105.29, aliases: []string{"bijie"}},

	// Gansu / Qinghai / Ningxia / Xinjiang / Tibet
	{name: "兰州", province: "甘肃", lat: 36.06, lon: 103.83, aliases: []string{"lanzhou"}},
	{name: "天水", province: "甘肃", lat: 34.58, lon: 105.72, aliases: []string{"tianshui"}},
	{name: "酒泉", province: "甘肃", lat: 39.73, lon: 98.49, aliases: []string{"jiuquan"}},
	{name: "嘉峪关", province: "甘肃", lat: 39.77, lon: 98.29, aliases: []string{"jiayuguan"}},
	{name: "西宁", province: "青海", lat: 36.62, lon: 101.78, aliases: []string{"xining"}},
	{name: "银川", province: "宁夏", lat: 38.49, lon: 106.23, aliases: []string{"yinchuan"}},
	{name: "中卫", province: "宁夏", lat: 37.50, lon: 105.20, aliases: []string{"zhongwei"}},
	{name: "石嘴山", province: "宁夏", lat: 39.02, lon: 106.38, aliases: []string{"shizuishan"}},
	{name: "乌鲁木齐", province: "新疆", lat: 43.83, lon: 87.62, aliases: []string{"urumqi", "wulumuqi"}},
	{name: "克拉玛依", province: "新疆", lat: 45.58, lon: 84.89, aliases: []string{"karamay", "kelamayi"}},
	{name: "伊犁", province: "新疆", lat: 43.92, lon: 81.32, aliases: []string{"yili", "伊宁"}},
	{name: "喀什", province: "新疆", lat: 39.47, lon: 75.99, aliases: []string{"kashgar", "kashi"}},
	{name: "库尔勒", province: "新疆", lat: 41.73, lon: 86.17, aliases: []string{"korla", "巴音郭楞"}},
	{name: "哈密", province: "新疆", lat: 42.82, lon: 93.51, aliases: []string{"hami"}},
	{name: "吐鲁番", province: "新疆", lat: 42.95, lon: 89.19, aliases: []string{"turpan"}},
	{name: "拉萨", province: "西藏", lat: 29.65, lon: 91.17, aliases: []string{"lhasa", "lasa"}},
	{name: "日喀则", province: "西藏", lat: 29.27, lon: 88.88, aliases: []string{"shigatse"}},
	{name: "林芝", province: "西藏", lat: 29.65, lon: 94.36, aliases: []string{"nyingchi"}},
}

var overseasCities = []overseasCityEntry{
	{countryCode: "HK", name: "香港", lat: 22.32, lon: 114.17, aliases: []string{"hong kong", "hongkong", "香港"}},
	{countryCode: "MO", name: "澳门", lat: 22.20, lon: 113.54, aliases: []string{"macau", "macao", "澳门"}},
	{countryCode: "TW", name: "台北", lat: 25.03, lon: 121.56, aliases: []string{"taipei", "台北", "新北", "桃园"}},
	{countryCode: "TW", name: "台中", lat: 24.15, lon: 120.67, aliases: []string{"taichung", "台中", "彰化"}},
	{countryCode: "TW", name: "高雄", lat: 22.63, lon: 120.30, aliases: []string{"kaohsiung", "高雄", "台南"}},
	{countryCode: "JP", name: "东京", lat: 35.69, lon: 139.69, aliases: []string{"tokyo", "东京"}},
	{countryCode: "JP", name: "大阪", lat: 34.69, lon: 135.50, aliases: []string{"osaka", "大阪"}},
	{countryCode: "KR", name: "首尔", lat: 37.57, lon: 126.98, aliases: []string{"seoul", "首尔", "仁川"}},
	{countryCode: "SG", name: "新加坡", lat: 1.35, lon: 103.82, aliases: []string{"singapore", "新加坡"}},
	{countryCode: "US", name: "洛杉矶", lat: 34.05, lon: -118.24, aliases: []string{"los angeles", "洛杉矶"}},
	{countryCode: "US", name: "圣何塞", lat: 37.34, lon: -121.89, aliases: []string{"san jose", "santa clara", "silicon valley", "圣何塞", "硅谷"}},
	{countryCode: "US", name: "西雅图", lat: 47.61, lon: -122.33, aliases: []string{"seattle", "西雅图"}},
	{countryCode: "US", name: "纽约", lat: 40.71, lon: -74.01, aliases: []string{"new york", "newark", "纽约"}},
	{countryCode: "US", name: "达拉斯", lat: 32.78, lon: -96.80, aliases: []string{"dallas", "达拉斯"}},
	{countryCode: "US", name: "阿什本", lat: 39.04, lon: -77.49, aliases: []string{"ashburn", "virginia", "阿什本"}},
	{countryCode: "US", name: "芝加哥", lat: 41.88, lon: -87.63, aliases: []string{"chicago", "芝加哥"}},
	{countryCode: "US", name: "迈阿密", lat: 25.76, lon: -80.19, aliases: []string{"miami", "迈阿密"}},
	{countryCode: "DE", name: "法兰克福", lat: 50.11, lon: 8.68, aliases: []string{"frankfurt", "法兰克福"}},
	{countryCode: "GB", name: "伦敦", lat: 51.51, lon: -0.13, aliases: []string{"london", "伦敦"}},
	{countryCode: "NL", name: "阿姆斯特丹", lat: 52.37, lon: 4.90, aliases: []string{"amsterdam", "阿姆斯特丹"}},
	{countryCode: "FR", name: "巴黎", lat: 48.86, lon: 2.35, aliases: []string{"paris", "巴黎"}},
	{countryCode: "AU", name: "悉尼", lat: -33.87, lon: 151.21, aliases: []string{"sydney", "悉尼"}},
	{countryCode: "AU", name: "墨尔本", lat: -37.81, lon: 144.96, aliases: []string{"melbourne", "墨尔本"}},
	{countryCode: "CA", name: "温哥华", lat: 49.28, lon: -123.12, aliases: []string{"vancouver", "温哥华"}},
	{countryCode: "CA", name: "多伦多", lat: 43.65, lon: -79.38, aliases: []string{"toronto", "多伦多"}},
	{countryCode: "RU", name: "莫斯科", lat: 55.76, lon: 37.62, aliases: []string{"moscow", "莫斯科"}},
}

var countryDefaultCoords = map[string][2]float64{
	"CN": {35.80, 104.19},
	"HK": {22.32, 114.17},
	"MO": {22.20, 113.54},
	"TW": {25.03, 121.56},
	"JP": {35.69, 139.69},
	"KR": {37.57, 126.98},
	"SG": {1.35, 103.82},
	"MY": {3.14, 101.69},
	"TH": {13.76, 100.50},
	"VN": {10.82, 106.63},
	"PH": {14.60, 120.98},
	"ID": {-6.21, 106.85},
	"IN": {19.08, 72.88},
	"US": {37.34, -121.89},
	"CA": {43.65, -79.38},
	"MX": {19.43, -99.13},
	"BR": {-23.55, -46.63},
	"AR": {-34.60, -58.38},
	"CL": {-33.45, -70.67},
	"GB": {51.51, -0.13},
	"DE": {50.11, 8.68},
	"FR": {48.86, 2.35},
	"NL": {52.37, 4.90},
	"CH": {47.37, 8.54},
	"IT": {45.46, 9.19},
	"ES": {40.42, -3.70},
	"SE": {59.33, 18.07},
	"FI": {60.17, 24.94},
	"NO": {59.91, 10.75},
	"DK": {55.68, 12.57},
	"PL": {52.23, 21.01},
	"IE": {53.35, -6.26},
	"LU": {49.61, 6.13},
	"AT": {48.21, 16.37},
	"BE": {50.85, 4.35},
	"CZ": {50.08, 14.44},
	"RU": {55.76, 37.62},
	"TR": {41.01, 28.98},
	"UA": {50.45, 30.52},
	"AU": {-33.87, 151.21},
	"NZ": {-36.85, 174.76},
	"AE": {25.20, 55.27},
	"IL": {32.09, 34.78},
	"SA": {24.71, 46.68},
	"ZA": {-26.20, 28.05},
	"EG": {30.04, 31.24},
	"KZ": {43.24, 76.89},
}

// ResolveFuzzyCoord maps GeoIP / QQWry country & city fields into offline fuzzy
// coordinates and a concise Chinese region label (city-level for China when available).
func ResolveFuzzyCoord(countryCode, countryName, city string) FuzzyCoordResult {
	cc := normalizeCountryCode(countryCode)
	cityClean := strings.TrimSpace(city)
	countryClean := strings.TrimSpace(countryName)

	// Detect HK / MO / TW even if caller only provided Chinese city or country text.
	combined := strings.TrimSpace(cityClean + " " + countryClean)
	if cc == "" || cc == "CN" {
		if strings.Contains(combined, "香港") || strings.Contains(strings.ToLower(combined), "hong kong") {
			cc = "HK"
		} else if strings.Contains(combined, "澳门") || strings.Contains(strings.ToLower(combined), "macau") || strings.Contains(strings.ToLower(combined), "macao") {
			cc = "MO"
		} else if strings.Contains(combined, "台湾") || strings.Contains(combined, "台灣") || strings.Contains(strings.ToLower(combined), "taiwan") {
			cc = "TW"
		}
	}

	// 1. China mainland city & province resolution.
	if cc == "CN" || cc == "" {
		if res, ok := matchChinaCityOrProvince(cityClean, countryClean); ok {
			return res
		}
	}

	// 2. Overseas / HK / MO / TW specific city match.
	if cityClean != "" || countryClean != "" {
		if res, ok := matchOverseasCity(cc, cityClean); ok {
			return res
		}
	}

	// 3. Country-level fallback coordinates.
	if cc != "" {
		if pair, ok := countryDefaultCoords[cc]; ok {
			label := CountryNameZH(cc)
			if label == "" || label == cc {
				if countryClean != "" {
					label = countryClean
				} else {
					label = cc
				}
			}
			// Preserve city detail for HK/MO/TW or overseas if meaningful.
			regionName := label
			if cityClean != "" && cityClean != label && !strings.EqualFold(cityClean, cc) && cc != "CN" {
				if cc == "HK" || cc == "MO" {
					regionName = label
				} else {
					regionName = label + " " + cityClean
				}
			}
			return FuzzyCoordResult{
				Latitude:    pair[0],
				Longitude:   pair[1],
				RegionCode:  cc,
				RegionName:  regionName,
				ShortCity:   label,
				CityMatched: cc == "HK" || cc == "MO" || cc == "SG",
				OK:          true,
			}
		}
	}

	return FuzzyCoordResult{}
}

func matchChinaCityOrProvince(cityRaw, countryRaw string) (FuzzyCoordResult, bool) {
	candidates := make([]string, 0, 2)
	if s := strings.TrimSpace(cityRaw); s != "" {
		candidates = append(candidates, s)
	}
	if s := strings.TrimSpace(countryRaw); s != "" && s != "中国" && s != "中国大陆" && !strings.EqualFold(s, "china") {
		candidates = append(candidates, s)
	}
	if len(candidates) == 0 {
		return FuzzyCoordResult{}, false
	}

	for _, text := range candidates {
		// Disambiguate matched province first so cities sharing names across provinces (e.g. 泰州/台州, 宿州/苏州, 抚州/福州)
		// pick the right province when province context is present.
		matchedProv := findChinaProvince(text)
		lower := strings.ToLower(text)

		// Direct municipality check (北京/上海/天津/重庆).
		for _, m := range chinaMunicipalities {
			if containsCityToken(text, lower, m.name, m.aliases) {
				return FuzzyCoordResult{
					Latitude:    m.lat,
					Longitude:   m.lon,
					RegionCode:  "CN",
					RegionName:  m.name,
					ShortCity:   m.name,
					CityMatched: true,
					OK:          true,
				}, true
			}
		}

		// Search prefecture-level cities (prefer entries whose province matches matchedProv).
		var best *cityCoordEntry
		var bestScore int
		for i := range chinaCities {
			c := &chinaCities[i]
			if c.province == "" {
				continue // municipalities already checked above
			}
			// Guard against "吉林" province name falsely matching 吉林市 when another Jilin city (e.g. "吉林 长春") is present.
			if c.name == "吉林" && matchedProv != nil && matchedProv.name == "吉林" {
				if !strings.Contains(text, "吉林市") && !strings.HasSuffix(strings.TrimSpace(text), "吉林 吉林") && strings.TrimSpace(text) != "吉林" {
					continue
				}
			}
			if !containsCityToken(text, lower, c.name, c.aliases) {
				continue
			}
			score := len(c.name) * 10
			if matchedProv != nil && c.province == matchedProv.name {
				score += 100
			}
			if score > bestScore {
				bestScore = score
				best = c
			}
		}
		if best != nil {
			regionName := best.name
			if best.province != "" {
				regionName = best.province + " " + best.name
			}
			return FuzzyCoordResult{
				Latitude:    best.lat,
				Longitude:   best.lon,
				RegionCode:  "CN",
				RegionName:  regionName,
				ShortCity:   best.name,
				CityMatched: true,
				OK:          true,
			}, true
		}

		// Province fallback (covers smaller counties/towns inside any Chinese province).
		if matchedProv != nil {
			regionName := formatCleanChinaRegion(text, matchedProv.name)
			shortLabel := matchedProv.capital
			if shortLabel == "" {
				shortLabel = matchedProv.name
			}
			return FuzzyCoordResult{
				Latitude:    matchedProv.lat,
				Longitude:   matchedProv.lon,
				RegionCode:  "CN",
				RegionName:  regionName,
				ShortCity:   shortLabel,
				CityMatched: true,
				OK:          true,
			}, true
		}
	}

	return FuzzyCoordResult{}, false
}

func findChinaProvince(text string) *provinceCoordEntry {
	lower := strings.ToLower(text)
	for i := range chinaProvinces {
		p := &chinaProvinces[i]
		if strings.Contains(text, p.name) {
			return p
		}
		for _, a := range p.aliases {
			if a != "" && strings.Contains(lower, strings.ToLower(a)) {
				return p
			}
		}
	}
	return nil
}

func containsCityToken(text, lower, name string, aliases []string) bool {
	if name != "" && strings.Contains(text, name) {
		return true
	}
	for _, a := range aliases {
		if a == "" {
			continue
		}
		al := strings.ToLower(a)
		if isASCII(al) {
			if containsWordASCII(lower, al) {
				return true
			}
		} else if strings.Contains(text, a) {
			return true
		}
	}
	return false
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func containsWordASCII(haystack, needle string) bool {
	idx := strings.Index(haystack, needle)
	for idx >= 0 {
		beforeOK := idx == 0 || !isASCIILetter(haystack[idx-1])
		end := idx + len(needle)
		afterOK := end == len(haystack) || !isASCIILetter(haystack[end])
		if beforeOK && afterOK {
			return true
		}
		next := strings.Index(haystack[idx+1:], needle)
		if next < 0 {
			break
		}
		idx = idx + 1 + next
	}
	return false
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func formatCleanChinaRegion(raw, provName string) string {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return provName
	}
	// Strip leading "中国" if present.
	clean = strings.TrimSpace(strings.TrimPrefix(clean, "中国"))
	if clean == "" {
		return provName
	}
	// Collapse excessive whitespace and cap at first 2 segments (e.g. "浙江 义乌").
	fields := strings.Fields(clean)
	if len(fields) >= 2 {
		return fields[0] + " " + fields[1]
	}
	if len(clean) > 24 {
		return provName
	}
	return clean
}

func matchOverseasCity(cc, cityRaw string) (FuzzyCoordResult, bool) {
	text := strings.TrimSpace(cityRaw)
	if text == "" {
		return FuzzyCoordResult{}, false
	}
	lower := strings.ToLower(text)
	for _, entry := range overseasCities {
		if cc != "" && entry.countryCode != cc {
			continue
		}
		if containsCityToken(text, lower, entry.name, entry.aliases) {
			countryZH := CountryNameZH(entry.countryCode)
			regionName := entry.name
			if countryZH != "" && countryZH != entry.name && entry.countryCode != "HK" && entry.countryCode != "MO" && entry.countryCode != "SG" {
				regionName = countryZH + " " + entry.name
			}
			return FuzzyCoordResult{
				Latitude:    entry.lat,
				Longitude:   entry.lon,
				RegionCode:  entry.countryCode,
				RegionName:  regionName,
				ShortCity:   entry.name,
				CityMatched: true,
				OK:          true,
			}, true
		}
	}
	return FuzzyCoordResult{}, false
}

// IsCoarseOrDefaultNodeGeo reports whether a node's stored geography/coordinates
// are unset, auto-locate placeholders, or generic country-level defaults that
// can safely be refined automatically from the node's public IP address.
func IsCoarseOrDefaultNodeGeo(regionCode, regionName string, lat, lon float64) bool {
	if math.Abs(lat) < 0.0001 && math.Abs(lon) < 0.0001 {
		return true
	}
	name := strings.TrimSpace(regionName)
	switch name {
	case "", "中国", "中国大陆", "China", "CN", "自动定位", "未识别", "未知":
		return true
	}
	cc := normalizeCountryCode(regionCode)
	// Legacy preset defaults for China mainland without a specific city.
	if cc == "CN" && ((nearCoord(lat, 35.80) && nearCoord(lon, 116.40)) || (nearCoord(lat, 35.80) && nearCoord(lon, 104.19))) {
		return true
	}
	return false
}

func nearCoord(a, b float64) bool {
	return math.Abs(a-b) < 0.02
}
