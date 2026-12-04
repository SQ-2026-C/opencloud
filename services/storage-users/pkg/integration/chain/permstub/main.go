//go:build integration

// Command permstub is the stub of the permissions service (settings) used by
// the IT-GSuM integration tests.
//
// It sits outside the chain under test (gateway -> storage-users -> MinIO):
// storage-users asks it whether the user may create a space (Drives.Create)
// and the gateway may ask it for other permissions. It authorizes everything
// and writes one line per call to stdout, so the container log doubles as a
// journal of what crossed this side connector.
//
// The tests build it with CGO_ENABLED=0 GOOS=linux and copy the binary into a
// container of the image under test.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"

	permissions "github.com/cs3org/go-cs3apis/cs3/permissions/v1beta1"
	rpc "github.com/cs3org/go-cs3apis/cs3/rpc/v1beta1"
	"google.golang.org/grpc"
)

type allowAll struct {
	permissions.UnimplementedPermissionsAPIServer
}

func (allowAll) CheckPermission(_ context.Context, req *permissions.CheckPermissionRequest) (*permissions.CheckPermissionResponse, error) {
	fmt.Printf("CheckPermission permission=%q subject=%q -> OK\n",
		req.GetPermission(), req.GetSubjectRef().GetUserId().GetOpaqueId())
	return &permissions.CheckPermissionResponse{Status: &rpc.Status{Code: rpc.Code_CODE_OK}}, nil
}

func main() {
	addr := flag.String("addr", "0.0.0.0:9191", "gRPC listen address")
	flag.Parse()

	lis, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatalf("listen %s: %v", *addr, err)
	}
	srv := grpc.NewServer()
	permissions.RegisterPermissionsAPIServer(srv, allowAll{})
	fmt.Printf("permstub listening on %s\n", *addr)
	if err := srv.Serve(lis); err != nil {
		log.Fatalf("serve: %v", err)
	}
}
