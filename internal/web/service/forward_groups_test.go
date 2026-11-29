package service

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestForwardGroupSyncsRemoteBindingAndRetries(t *testing.T) {
	newForwardTestDB(t)
	useTestRuntimeManager(t)

	const key = "2b61e44c-5143-435c-8704-4568f57f26ac"
	requests := make(chan model.ForwardGroupSpec, 8)
	nextRequest := func() model.ForwardGroupSpec {
		t.Helper()
		select {
		case req := <-requests:
			return req
		default:
			t.Fatal("owner did not receive a forward rule request")
			return model.ForwardGroupSpec{}
		}
	}
	var ready atomic.Bool
	nodeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/panel/api/inbounds/list":
			_, _ = w.Write([]byte(`{"success":true,"obj":[{"id":91,"tag":"remote-in"}]}`))
		case "/panel/api/forward/nodeGroup/" + key:
			if r.Header.Get("Authorization") != "Bearer node-sync-test" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			var spec model.ForwardGroupSpec
			if err := json.NewDecoder(r.Body).Decode(&spec); err != nil {
				t.Error(err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			requests <- spec
			if !ready.Load() {
				_, _ = w.Write([]byte(`{"success":false,"msg":"temporarily offline"}`))
				return
			}
			_, _ = w.Write([]byte(`{"success":true}`))
		default:
			t.Errorf("unexpected node route %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(nodeServer.Close)
	host, portText, err := net.SplitHostPort(nodeServer.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(portText)
	node := model.Node{Name: "gateway", Scheme: "http", Port: port, Address: host, ApiToken: "node-sync-test", Enable: true, AllowPrivateAddress: true}
	db := database.GetDB()
	if err := db.Create(&node).Error; err != nil {
		t.Fatal(err)
	}

	local := model.Inbound{Tag: "local-in", Port: 6400, Protocol: model.VLESS}
	remote := model.Inbound{Tag: nodeTagPrefix(&node.Id) + "remote-in", Port: 6401, Protocol: model.VLESS, NodeID: &node.Id}
	for _, ib := range []*model.Inbound{&local, &remote} {
		if err := db.Create(ib).Error; err != nil {
			t.Fatal(err)
		}
	}

	s := &ForwardService{}
	if err := s.SaveSettings(ForwardSettings{GlobalDomains: "domain:example.com"}); err != nil {
		t.Fatal(err)
	}
	spec := model.ForwardGroupSpec{
		Rule:    model.ForwardRule{DestType: "socks", DestAddress: "proxy.example.com", DestPort: 1080, Enable: true, DomainLimit: true},
		Targets: []model.ForwardTarget{{ID: local.Id}, {ID: remote.Id}},
	}
	pending, err := s.SaveGroup(context.Background(), key, spec)
	if err != nil || len(pending) != 1 || pending[0].Error == "" {
		t.Fatalf("first delivery: pending=%+v err=%v", pending, err)
	}
	first := nextRequest()
	if len(first.Targets) != 1 || first.Targets[0].ID != 91 || first.InheritedDomains == nil || *first.InheritedDomains != "domain:example.com" {
		t.Fatalf("bad node projection: %+v", first)
	}
	active, err := s.ActiveRules()
	if err != nil || len(active) != 1 || active[0].InboundTag != local.Tag {
		t.Fatalf("rules applied on master: %+v, %v", active, err)
	}
	ready.Store(true)
	s.RetryDeliveries()
	nextRequest()
	pending, err = s.PendingDeliveries()
	if err != nil || len(pending) != 0 {
		t.Fatalf("retry did not clear pending delivery: %+v, %v", pending, err)
	}
	if pending, err = s.EnableGroup(context.Background(), key, false); err != nil || len(pending) != 0 {
		t.Fatalf("disable: pending=%+v err=%v", pending, err)
	}
	if nextRequest().Rule.Enable {
		t.Fatal("downstream did not receive disable")
	}
	if pending, err = s.SaveGroup(context.Background(), key, model.ForwardGroupSpec{}); err != nil || len(pending) != 0 {
		t.Fatalf("delete: pending=%+v err=%v", pending, err)
	}
	if del := nextRequest(); len(del.Targets) != 0 {
		t.Fatalf("downstream did not receive removal: %+v", del)
	}
}

func TestForwardGroupKeepsLegacyRuleAndRejectsAnotherGroup(t *testing.T) {
	newForwardTestDB(t)
	s := &ForwardService{}
	db := database.GetDB()
	inbounds := []model.Inbound{
		{Tag: "old-forward", Port: 4000, Protocol: model.VLESS},
		{Tag: "new-forward", Port: 4001, Protocol: model.VLESS},
	}
	if err := db.Create(&inbounds).Error; err != nil {
		t.Fatal(err)
	}
	legacy := model.ForwardRule{
		InboundTag: inbounds[0].Tag, Enable: true, DestType: "socks", DestAddress: "proxy.example.com", DestPort: 1080,
	}
	if err := s.Add(&legacy); err != nil {
		t.Fatal(err)
	}
	spec := model.ForwardGroupSpec{Rule: legacy, LegacyID: legacy.Id, Targets: []model.ForwardTarget{{ID: inbounds[0].Id}, {ID: inbounds[1].Id}}}
	spec.Rule.Enable = false
	if _, err := s.SaveGroup(context.Background(), "editable", spec); err != nil {
		t.Fatal(err)
	}
	rules, err := s.GetAll()
	if err != nil || len(rules) != 2 || rules[0].Id != legacy.Id || rules[0].Enable || rules[1].Enable {
		t.Fatalf("legacy conversion result: %+v, %v", rules, err)
	}
	spec.LegacyID = 0
	if _, err := s.SaveGroup(context.Background(), "conflict", spec); err == nil {
		t.Fatal("another group was allowed to claim the same inbounds")
	}
	rules, err = s.GetAll()
	if err != nil || len(rules) != 2 || rules[0].GroupKey != "editable" || rules[1].GroupKey != "editable" {
		t.Fatalf("failed add modified existing group: %+v, %v", rules, err)
	}
	if err := db.Model(&inbounds[0]).Update("tag", "renamed").Error; err != nil {
		t.Fatal(err)
	}
	spec.Targets = spec.Targets[:1]
	if _, err := s.SaveGroup(context.Background(), "renamed-conflict", spec); err == nil {
		t.Fatal("renaming an inbound allowed another group to claim its ID")
	}
	if _, err := s.SaveGroup(context.Background(), "editable", spec); err != nil {
		t.Fatal(err)
	}
	rules, err = s.GetAll()
	if err != nil || len(rules) != 1 || rules[0].Id != legacy.Id || rules[0].InboundTag != "renamed" {
		t.Fatalf("rename did not retain the binding: %+v, %v", rules, err)
	}
}
