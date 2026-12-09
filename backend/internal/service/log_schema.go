package service

import (
	"github.com/new-api-tools/backend/internal/compat"
	"github.com/new-api-tools/backend/internal/database"
)

// logs 表的可选列探测。
//
// new-api 在 v1.0.0 系列里把 Log.ChannelName 改成了只读虚拟字段
// （gorm:"->"），AutoMigrate 不再创建 logs.channel_name 列；而旧库
// （v0.9 及更早导出的结构）确实有这一列。直接写 channel_name 会让
// 新库上的查询报 "no such column"，因此所有引用都必须先探测。

// logHasChannelName 判断日志库的 logs 表是否存在 channel_name 列。
func logHasChannelName(m *database.Manager) bool {
	if m == nil {
		return false
	}
	if m.IsCH {
		// ClickHouse 的固定 DDL 里没有 channel_name。
		return false
	}
	schema := compat.DetectManager(m)
	if schema.HasTable("logs") {
		return schema.HasColumn("logs", "channel_name")
	}
	return m.ColumnExists("logs", "channel_name")
}

// logHasRequestID 判断 logs.request_id 是否存在（v1.0.0-rc.20+）。
func logHasRequestID(m *database.Manager) bool {
	if m == nil {
		return false
	}
	if m.IsCH {
		return true
	}
	schema := compat.DetectManager(m)
	if schema.HasTable("logs") {
		return schema.HasColumn("logs", "request_id")
	}
	return m.ColumnExists("logs", "request_id")
}

// logHasUpstreamRequestID 判断 logs.upstream_request_id 是否存在。
func logHasUpstreamRequestID(m *database.Manager) bool {
	if m == nil {
		return false
	}
	if m.IsCH {
		return true
	}
	schema := compat.DetectManager(m)
	if schema.HasTable("logs") {
		return schema.HasColumn("logs", "upstream_request_id")
	}
	return m.ColumnExists("logs", "upstream_request_id")
}
