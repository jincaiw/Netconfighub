package handler

import (
	"errors"
	"github.com/netconfighub/netconfighub/internal/service"
	"net/http"

	"github.com/gin-gonic/gin"
)

func (r *Router) getConfig(c *gin.Context) {
	key := c.Param("key")
	if key == "" {
		BadRequest(c, "缺少 key 参数")
		return
	}
	value, err := r.configService.Get(c.Request.Context(), key)
	if err != nil {
		Error(c, http.StatusNotFound, 404, "配置项不存在")
		return
	}
	Success(c, gin.H{"key": key, "value": value})
}

func (r *Router) setConfig(c *gin.Context) {
	var req struct {
		Key    string            `json:"key"`
		Value  string            `json:"value"`
		Values map[string]string `json:"values"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "请求参数错误")
		return
	}
	if req.Key != "" && req.Value != "" && req.Values == nil {
		req.Values = map[string]string{req.Key: req.Value}
	} else if req.Key != "" || req.Value != "" || len(req.Values) == 0 {
		BadRequest(c, "请选择一个配置项或一组配置")
		return
	}
	if err := r.configService.SetMany(c.Request.Context(), req.Values); err != nil {
		if errors.Is(err, service.ErrInvalidSetting) {
			BadRequest(c, err.Error())
			return
		}
		DatabaseError(c, err, "保存配置失败")
		return
	}
	r.auditLog(c, "update", "config", 0, "更新备份或脱敏策略")
	Success(c, nil)
}

func (r *Router) listConfigs(c *gin.Context) {
	configs, err := r.configService.List(c.Request.Context())
	if err != nil {
		DatabaseError(c, err, "查询配置失败")
		return
	}
	Success(c, configs)
}
