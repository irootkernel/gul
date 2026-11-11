package gateway

import (
	"context"
	"time"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/provider"
)

var _ provider.ResultsV2Port = v2Port{}

func (p v2Port) ListOrchestratedSessionResults(ctx context.Context, request *pb.ListOrchestratedSessionResultsRequest) (*pb.ListOrchestratedSessionResultsResponse, error) {
	c, err := p.g.client()
	if err != nil {
		return nil, err
	}
	return callV2(ctx, c, "OrchestrationService.ListOrchestratedSessionResults", request, false, 5*time.Second, c.orchestrationV2.ListOrchestratedSessionResults)
}
func (p v2Port) CollectSpecialistTask(ctx context.Context, request *pb.CollectSpecialistTaskRequest) (*pb.CollectSpecialistTaskResponse, error) {
	c, err := p.g.client()
	if err != nil {
		return nil, err
	}
	return callV2(ctx, c, "BrokerService.CollectSpecialistTask", request, false, 5*time.Second, c.brokerV2.CollectSpecialistTask)
}
func (p v2Port) CollectGroup(ctx context.Context, request *pb.CollectGroupRequest) (*pb.CollectGroupResponse, error) {
	c, err := p.g.client()
	if err != nil {
		return nil, err
	}
	return callV2(ctx, c, "GroupService.CollectGroup", request, false, 5*time.Second, c.groupV2.CollectGroup)
}
