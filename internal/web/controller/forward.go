package controller

import (
	"errors"
	"strconv"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/middleware"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// ForwardController handles CRUD for port-forwarding rules under /panel/api/forward.
type ForwardController struct {
	forwardService service.ForwardService
	xrayService    service.XrayService
}

// NewForwardController creates a ForwardController and registers its routes.
func NewForwardController(g *gin.RouterGroup) *ForwardController {
	a := &ForwardController{}
	a.initRouter(g)
	return a
}

func (a *ForwardController) initRouter(g *gin.RouterGroup) {
	g.GET("/list", a.list)
	g.POST("/add", a.add)
	g.POST("/update/:id", a.update)
	g.POST("/del/:id", a.del)
	g.POST("/setEnable/:id", a.setEnable)
	g.POST("/check/:id", a.check)
	g.GET("/settings", a.getSettings)
	g.POST("/settings", a.saveSettings)
	g.GET("/pending", a.pending)
	g.POST("/groups/:key", a.saveGroup)
	g.POST("/groups/:key/delete", a.deleteGroup)
	g.POST("/groups/:key/enable", a.enableGroup)
	g.POST("/nodeGroup/:key", a.applyNodeGroup)
	g.POST("/nodeGroup/:key/check/:inboundId", a.checkNodeGroupTarget)
}

func (a *ForwardController) list(c *gin.Context) {
	rules, err := a.forwardService.GetAllWithStatus()
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.portForward.toasts.obtain"), err)
		return
	}
	jsonObj(c, rules, nil)
}

// check probes one rule right now and returns it with fresh Check* fields.
func (a *ForwardController) check(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	rule, err := a.forwardService.GetByID(id)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if err := a.forwardService.CheckRule(c.Request.Context(), rule); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonMsgObj(c, I18nWeb(c, "pages.portForward.toasts.checkDone"), rule, nil)
}

func (a *ForwardController) getSettings(c *gin.Context) {
	fs, err := a.forwardService.GetSettings()
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonObj(c, fs, nil)
}

// saveSettings persists both knobs; a changed global whitelist alters the
// generated routing, so xray is flagged for a (hot) reload.
func (a *ForwardController) saveSettings(c *gin.Context) {
	fs, ok := middleware.BindAndValidate[service.ForwardSettings](c)
	if !ok {
		return
	}
	before, err := a.forwardService.GetSettings()
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if err := a.forwardService.SaveSettings(*fs); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if after, err := a.forwardService.GetSettings(); err == nil && after.GlobalDomains != before.GlobalDomains {
		a.xrayService.SetToNeedRestart()
		if err := a.forwardService.QueueGlobalForwardDomains(c.Request.Context()); err != nil {
			jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
			return
		}
	}
	jsonMsg(c, I18nWeb(c, "pages.portForward.toasts.settingsSaved"), nil)
}

func (a *ForwardController) add(c *gin.Context) {
	rule, ok := middleware.BindAndValidate[model.ForwardRule](c)
	if !ok {
		return
	}
	if err := a.forwardService.Add(rule); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonMsgObj(c, I18nWeb(c, "pages.portForward.toasts.createSuccess"), rule, nil)
	a.xrayService.SetToNeedRestart()
}

func (a *ForwardController) update(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	rule := &model.ForwardRule{Id: id}
	if !middleware.BindAndValidateInto(c, rule) {
		return
	}
	rule.Id = id
	if err := a.forwardService.Update(rule); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonMsgObj(c, I18nWeb(c, "pages.portForward.toasts.updateSuccess"), rule, nil)
	a.xrayService.SetToNeedRestart()
}

func (a *ForwardController) del(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if err := a.forwardService.Delete(id); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonMsgObj(c, I18nWeb(c, "pages.portForward.toasts.deleteSuccess"), id, nil)
	a.xrayService.SetToNeedRestart()
}

func (a *ForwardController) setEnable(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	type form struct {
		Enable bool `json:"enable" form:"enable"`
	}
	var f form
	if err := c.ShouldBind(&f); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if err := a.forwardService.SetEnable(id, f.Enable); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonMsg(c, I18nWeb(c, "pages.portForward.toasts.updateSuccess"), nil)
	a.xrayService.SetToNeedRestart()
}

func forwardGroupKey(c *gin.Context) (string, bool) {
	key := c.Param("key")
	id, err := uuid.Parse(key)
	if err != nil || id == uuid.Nil || key != id.String() {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), errors.New("invalid forward rule group"))
		return "", false
	}
	return key, true
}

func (a *ForwardController) pending(c *gin.Context) {
	items, err := a.forwardService.PendingDeliveries()
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.portForward.toasts.obtain"), err)
		return
	}
	jsonObj(c, items, nil)
}

func validForwardGroupRule(rule model.ForwardRule) bool {
	return (rule.DestType == "http" || rule.DestType == "socks") &&
		strings.TrimSpace(rule.DestAddress) != "" && rule.DestPort >= 1 && rule.DestPort <= 65535
}

func (a *ForwardController) saveGroup(c *gin.Context) {
	key, ok := forwardGroupKey(c)
	if !ok {
		return
	}
	spec, ok := middleware.BindAndValidate[model.ForwardGroupSpec](c)
	if !ok {
		return
	}
	if len(spec.Targets) == 0 || spec.InheritedDomains != nil || !validForwardGroupRule(spec.Rule) {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), errors.New("select at least one inbound and enter a valid proxy address"))
		return
	}
	pending, err := a.forwardService.SaveGroup(c.Request.Context(), key, *spec)
	jsonMsgObj(c, I18nWeb(c, "pages.portForward.toasts.updateSuccess"), pending, err)
}

func (a *ForwardController) deleteGroup(c *gin.Context) {
	key, ok := forwardGroupKey(c)
	if !ok {
		return
	}
	pending, err := a.forwardService.SaveGroup(c.Request.Context(), key, model.ForwardGroupSpec{})
	jsonMsgObj(c, I18nWeb(c, "pages.portForward.toasts.deleteSuccess"), pending, err)
}

func (a *ForwardController) enableGroup(c *gin.Context) {
	key, ok := forwardGroupKey(c)
	if !ok {
		return
	}
	var form struct {
		Enable bool `json:"enable"`
	}
	if err := c.ShouldBindJSON(&form); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	pending, err := a.forwardService.EnableGroup(c.Request.Context(), key, form.Enable)
	jsonMsgObj(c, I18nWeb(c, "pages.portForward.toasts.updateSuccess"), pending, err)
}

func (a *ForwardController) applyNodeGroup(c *gin.Context) {
	key, ok := forwardGroupKey(c)
	if !ok {
		return
	}
	spec, ok := middleware.BindAndValidate[model.ForwardGroupSpec](c)
	if !ok {
		return
	}
	if spec.InheritedDomains == nil || spec.LegacyID != 0 || (len(spec.Targets) > 0 && !validForwardGroupRule(spec.Rule)) {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), errors.New("invalid node forward rule delivery"))
		return
	}
	pending, err := a.forwardService.SaveGroup(c.Request.Context(), key, *spec)
	if err == nil && len(pending) > 0 {
		err = errors.New("forward rule is pending on a downstream node")
	}
	jsonMsg(c, "", err)
}

func (a *ForwardController) checkNodeGroupTarget(c *gin.Context) {
	key, ok := forwardGroupKey(c)
	if !ok {
		return
	}
	id, err := strconv.Atoi(c.Param("inboundId"))
	if err != nil || id <= 0 {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), errors.New("invalid forward rule inbound"))
		return
	}
	rule, err := a.forwardService.GetGroupTarget(key, id)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	if err := a.forwardService.CheckRule(c.Request.Context(), rule); err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonObj(c, model.ForwardRule{
		CheckedAt: rule.CheckedAt, CheckOK: rule.CheckOK, CheckIP: rule.CheckIP,
		CheckGeo: rule.CheckGeo, CheckMs: rule.CheckMs, CheckErr: rule.CheckErr,
	}, nil)
}
