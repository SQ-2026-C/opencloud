// Package chain holds the integration tests IT-GSuM-01 to IT-GSuM-20 of the
// chain gateway -> storage-users -> MinIO (Entrega 2, equipo C).
//
// Objects of test: the connectors K-GSu (gRPC CS3, gateway -> storage-users)
// and K-SuM (HTTP S3 API signed with SigV4, storage-users -> MinIO), the data
// that crosses them and what happens when a part fails, hangs or cuts the
// connection.
//
// Strategy: top-down in two steps.
//
//   - TestPaso1 (IT-GSuM-01 to 06): sub-structure gateway + storage-users;
//     MinIO is replaced by a WireMock stub programmed from
//     contracts/s3-blobstore.json and published under the alias "minio".
//   - TestPaso2 (IT-GSuM-07 to 20): the stub is replaced by a real MinIO;
//     Toxiproxy sits transparently on K-SuM to inject faults. IT-GSuM-19 and
//     20 are the two business flows.
//
// Inside each sub-structure components and connectors are real (the image
// built from this repository). Only parties outside the chain are
// substituted: the authentication services (the test signs a JWT with
// OC_JWT_SECRET) and the permissions service (permstub, allow-all). NATS is
// real infrastructure (service registry and events).
//
// Every case is a subtest named by its ID (TestPaso2/IT-GSuM-11/16MiB+1).
// Run everything with one command from the repository root:
//
//	services/storage-users/pkg/integration/chain/run-it.sh
//
// or one step: run-it.sh paso1 | paso2. The tests are behind the build tag
// "integration", so a plain go test ./... does not start containers.
package chain
