package ui

// gifActionIndex 把动作键解析成下拉下标，供测试与界面共用。
//
// 集中一个解析函数，而不是让调用方记住下标：插入新动作时只有这里需要核对。
func gifActionIndex(key string) int {
	for i, candidate := range gifActionKeys {
		if candidate == key {
			return i
		}
	}
	return 0
}
