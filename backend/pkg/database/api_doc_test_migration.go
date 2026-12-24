package database

import "gorm.io/gorm"

// dropAPIDocMaxEndpointsColumn 删除已废弃的接口数量上限列。接口文档测试现在始终
// 解析并测试文档内的全部接口，接口数量不再可配置。
func dropAPIDocMaxEndpointsColumn(db *gorm.DB) error {
	if !db.Migrator().HasColumn(&APIDocTestTask{}, "max_endpoints") {
		return nil
	}
	return db.Migrator().DropColumn(&APIDocTestTask{}, "max_endpoints")
}
