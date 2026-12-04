# Pruebas de integración IT-GSuM: gateway → storage-users → MinIO

Implementación del documento *Diseño de la prueba de integración gateway → storage-users → MinIO (top-down)*,
Entrega 2, equipo C. Go + testcontainers-go (v0.44.0, ya en `go.mod`), etiqueta de compilación `integration`.

## Ejecutar

Desde la raíz del repositorio:

```bash
services/storage-users/pkg/integration/chain/run-it.sh          # Paso 1 y Paso 2
services/storage-users/pkg/integration/chain/run-it.sh paso1    # solo Paso 1
services/storage-users/pkg/integration/chain/run-it.sh paso2    # solo Paso 2
services/storage-users/pkg/integration/chain/run-it.sh IT-GSuM-11     # un caso (o solo el número: 11)
services/storage-users/pkg/integration/chain/run-it.sh 03 11 14       # varios casos
services/storage-users/pkg/integration/chain/run-it.sh 11/16MiB+1     # un subcaso
services/storage-users/pkg/integration/chain/run-it.sh --list         # casos disponibles
services/storage-users/pkg/integration/chain/mutants/run-mutants.sh   # adecuación: DI-1 a DI-7
```

El script construye las imágenes si faltan, ejecuta `go test -v` y al final imprime un veredicto por caso.
La salida completa queda en `evidence/go-test-*.log`. Si un paso falla, se guardan los logs de cada contenedor
y el diario de WireMock en `evidence/paso1/` o `evidence/paso2/` (`OC_IT_KEEP_LOGS=1` los guarda siempre).

Requisitos: Go, y Docker o Podman. Con Podman sin root, el script activa el socket del usuario
(`systemctl --user start podman.socket`) y exporta `DOCKER_HOST` y `TESTCONTAINERS_RYUK_DISABLED=true`.

Imágenes:

| Imagen | Origen |
|---|---|
| `opencloudeu/opencloud:dev` | Este repositorio, con `opencloud/docker/Dockerfile.multiarch` (lo mismo que `make -C opencloud dev-docker`). Tras cambiar el código: `run-it.sh rebuild`. |
| `opencloud-it/minio:7aac2a2` | Código oficial de MinIO compilado en `testdata/minio/Dockerfile`: las imágenes publicadas (`minio/minio`, `quay.io/minio/minio`) ya no se pueden descargar. |
| `wiremock/wiremock:3.13.1` | Stub S3 del Paso 1. |
| `ghcr.io/shopify/toxiproxy:2.12.0` | Inyección de fallos en K-SuM. |

## Estructura

| Archivo | Contenido |
|---|---|
| `paso1_test.go` | `TestPaso1`: IT-GSuM-01 a 06 (gateway + storage-users, MinIO como stub WireMock). |
| `paso2_test.go` | `TestPaso2`: IT-GSuM-07 a 18 y los flujos IT-GSuM-19 y 20 (MinIO real + Toxiproxy). |
| `env_test.go` | Entorno efímero: red, NATS, stub de settings, WireMock o MinIO con alias `minio`, Toxiproxy (`s3proxy`), storage-users y gateway. |
| `cs3_test.go` | Cliente de prueba en el papel de frontend/ocdav: token JWT firmado con `OC_JWT_SECRET`, CS3 por el gateway y adaptador de la URL de datos. |
| `oracle_test.go` | Oráculos del otro lado: cliente S3 independiente, diario de WireMock y API de Toxiproxy. |
| `contract_test.go` + `contracts/s3-blobstore.json` | Contrato ejecutable de K-SuM: programa el stub (consumidor, IT-GSuM-03) y se verifica contra MinIO (proveedor, IT-GSuM-14). |
| `permstub/` | Stub del servicio de permisos (settings), fuera de la cadena: autoriza todo. |
| `mutants/` | Defectos DI-1 a DI-7 como parches y el script que los inyecta uno por uno. |

Cada caso es una subprueba con su ID: `TestPaso2/IT-GSuM-11/16MiB+1`.

## Diferencias con el documento de diseño

- **Imagen**: la etiqueta real de `make -C opencloud dev-docker` es `opencloudeu/opencloud:dev` (el documento dice `opencloud/opencloud:dev`).
- **MinIO** se compila desde su código oficial (último commit, 12 feb 2026) porque sus imágenes ya no se publican.
- **Toxiproxy está en los dos pasos**, transparente: así la configuración de storage-users es idéntica en ambos
  (`STORAGE_USERS_DECOMPOSEDS3_ENDPOINT=http://s3proxy:8666`) y solo cambia el contenedor detrás del alias `minio`.
- **G-02, token de transferencia**: storage-users publica su servidor de datos (`expose_data_server: true`), así que el
  gateway entrega la URL de storage-users sin token de transferencia; el servidor de datos acepta el token del usuario
  (`x-access-token`).
- **Direcciones**: storage-users se encuentra por el registro de servicios en NATS. El gateway se direcciona con
  `dns:///gateway:9142` (`OC_REVA_GATEWAY`) para que las cadenas variantes de IT-GSuM-03b y 08 no se mezclen con la principal.
- **IT-GSuM-01**: como precondición crea el espacio personal del usuario, para que haya un espacio cuyo mount id comprobar.
- **IT-GSuM-06**: el "tiempo acotado" de G-05 se fijó en 30 s.
- **DI-7** es un defecto de configuración: el parche cambia la regla del registro que el entorno entrega al gateway, no el código de la imagen.
