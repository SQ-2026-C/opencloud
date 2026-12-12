/**
 * Functional requirements of the system under test, numbered and worded as in the delivery document
 * (team-C-p3, section 3.2). Tests reference them through tags (@FR-01 ...); the traceability reporter
 * reads this catalogue, so requirements without tests are reported as UNVERIFIED.
 *
 * Source tags (as in the document):
 *  - [E2E]  web/tests/e2e/features/... (the project's Gherkin UI scenarios).
 *  - [ACC]  opencloud/tests/acceptance/features/... (the project's API acceptance scenarios).
 *  - [CFG]  documented defaults of the environment variables.
 *  - [SUP]  reconstructed from the code or the observed behaviour: an assumption.
 *  - assumption: true when the source includes [SUP].
 */
export interface Requirement {
  id: string
  text: string
  source: string
  assumption: boolean
}

export const requirements: Requirement[] = [
  // ---------- F1: Subir y descargar archivos ----------
  {
    id: 'FR-01',
    text: 'El usuario puede subir uno o varios archivos a una carpeta de su espacio personal; al terminar, cada archivo aparece en la lista con su nombre y tamaño',
    source: '[E2E] (pasos de subida en varias features)',
    assumption: false
  },
  {
    id: 'FR-02',
    text: 'Un archivo descargado es idéntico byte a byte al que se subió, incluido un archivo de 0 bytes',
    source: '[SUP]',
    assumption: true
  },
  {
    id: 'FR-03',
    text: 'Si ya existe un recurso con el mismo nombre, el sistema muestra un diálogo de conflicto con las opciones Replace, Keep both y Skip (y Apply to all si hay varios conflictos). Replace sustituye el contenido, Keep both conserva los dos con nombres distintos y Skip no cambia nada',
    source: '[SUP] (ResourceConflictModal.vue)',
    assumption: true
  },
  // ---------- F2: Crear carpeta y renombrar ----------
  {
    id: 'FR-04',
    text: 'El usuario puede crear una carpeta o renombrar un recurso con un nombre válido; el recurso aparece con ese nombre y conserva su contenido',
    source: '[E2E] file-action/rename.feature',
    assumption: false
  },
  {
    id: 'FR-05',
    text: 'El sistema rechaza, con un mensaje y sin crear ni renombrar nada, un nombre que: esté vacío; contenga / o \\; sea . o ..; empiece o termine con espacio; supere 255 bytes; o ya exista en la carpeta',
    source: '[SUP] (useIsResourceNameValid.ts)',
    assumption: true
  },
  // ---------- F3: Compartir con usuarios ----------
  {
    id: 'FR-06',
    text: 'El propietario puede compartir un archivo o carpeta con otro usuario eligiendo un rol; el receptor lo ve en Shared with me',
    source: '[E2E] shares/share.feature, [ACC] apiSharingNg*',
    assumption: false
  },
  {
    id: 'FR-07',
    text: 'Con un rol de solo lectura, el receptor puede abrir y descargar, pero el sistema no le ofrece ni le permite renombrar, editar o borrar. Con un rol de edición, sí puede',
    source: '[ACC] apiSharingNg* [SUP en los nombres exactos de los roles]',
    assumption: true
  },
  {
    id: 'FR-08',
    text: 'Al dejar de compartir, el receptor pierde el acceso y el recurso desaparece de Shared with me',
    source: '[ACC]',
    assumption: false
  },
  // ---------- F4: Enlace público ----------
  {
    id: 'FR-09',
    text: 'El propietario crea un enlace desde Share → Add link y el enlace aparece en Public links con su rol. Para un archivo se ofrecen Can view y Can edit',
    source: '[E2E] shares/link.feature',
    assumption: false
  },
  {
    id: 'FR-10',
    text: 'Todo enlace exige contraseña. El diálogo propone una generada que cumple la política',
    source: '[CFG] OC_SHARING_PUBLIC_SHARE_MUST_HAVE_PASSWORD',
    assumption: false
  },
  {
    id: 'FR-11',
    text: 'La contraseña tiene de 8 a 72 caracteres, con al menos 1 mayúscula, 1 minúscula, 1 dígito y 1 carácter especial. La UI marca cada regla y deshabilita Copy link mientras alguna falle',
    source: '[CFG] OC_PASSWORD_POLICY_*; el tope de 72 es [SUP]',
    assumption: true
  },
  {
    id: 'FR-12',
    text: 'Una contraseña de la lista de prohibidas (p. ej. OpenCloud-1) se rechaza aunque cumpla las reglas',
    source: '[CFG] banned-password-list.txt, [E2E]',
    assumption: false
  },
  {
    id: 'FR-13',
    text: 'El visitante accede solo con la contraseña correcta. Sin contraseña no puede continuar; con una incorrecta ve "Incorrect password"',
    source: '[E2E] [SUP]',
    assumption: true
  },
  {
    id: 'FR-14',
    text: 'Con Can view el visitante lee pero no modifica; con Can edit modifica',
    source: '[ACC] [SUP]',
    assumption: true
  },
  {
    id: 'FR-15',
    text: 'No se acepta un vencimiento pasado. El enlace da acceso hasta que vence y no después, y el sistema informa el vencimiento fijado',
    source: '[E2E] [SUP]',
    assumption: true
  },
  {
    id: 'FR-16',
    text: 'Un enlace eliminado no da acceso',
    source: '[E2E]',
    assumption: false
  },
  {
    id: 'FR-17',
    text: 'Mientras el archivo está en la papelera, su enlace no da acceso',
    source: '[SUP]',
    assumption: true
  },
  {
    id: 'FR-18',
    text: 'Si se rechaza crear un enlace, la respuesta es un 4xx que indica el motivo',
    source: '[SUP] (así responde la API en los demás rechazos)',
    assumption: true
  },
  // ---------- F5: Papelera ----------
  {
    id: 'FR-19',
    text: 'Al borrar un recurso, desaparece de su carpeta y aparece en la papelera',
    source: '[ACC] coreApiTrashbin/trashbinFilesFolders.feature, [E2E] smoke/trashbinDelete.feature',
    assumption: false
  },
  {
    id: 'FR-20',
    text: 'Restaurar un recurso lo devuelve a su ubicación original con el mismo contenido (una carpeta, con todo su contenido)',
    source: '[ACC] coreApiTrashbinRestore/trashbinRestore.feature',
    assumption: false
  },
  {
    id: 'FR-21',
    text: 'Eliminar definitivamente quita el recurso de la papelera y ya no se puede restaurar',
    source: '[ACC] coreApiTrashbin/trashbinDelete.feature',
    assumption: false
  }
]
