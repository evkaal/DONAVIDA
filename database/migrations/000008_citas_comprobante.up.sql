-- Migración 000008: citas para agendar donación + comprobante de
-- donación + token FCM para notificaciones push.
--
-- Qué agrega:
--   1) Tabla `citas`: un donante móvil agenda una donación en una
--      institución para una fecha y hora. Estado 'pendiente' al crearla;
--      la institución la confirma o la cancela ('confirmada' /
--      'cancelada'); 'completada' es para cuando la donación ya se hizo.
--   2) Columna `comprobante_path` en `donaciones`: ruta relativa del
--      archivo de comprobante subido por el donante (POST
--      /api/donaciones/{id}/comprobante). Es distinta de la columna
--      `comprobante` que ya existía (varchar, la app la usa para la URL
--      del comprobante que registra al crear la donación).
--   3) Columna `fcm_token` en `usuarios_moviles`: token de Firebase
--      Cloud Messaging del dispositivo del donante, para que el aviso de
--      stock bajo le llegue como push aunque tenga la app cerrada.
--
-- Aplicar a mano en la VPS ANTES de reiniciar el backend con el código
-- nuevo (el backend NO corre migraciones al arrancar):
--   sudo -u postgres psql -d donavida -f database/migrations/000008_citas_comprobante.up.sql

CREATE TABLE IF NOT EXISTS citas (
  id serial PRIMARY KEY,
  usuario_movil_id int NOT NULL REFERENCES usuarios_moviles(id),
  institucion_id int NOT NULL REFERENCES instituciones(id),
  fecha_hora timestamptz NOT NULL,
  estado varchar(20) NOT NULL DEFAULT 'pendiente' CHECK (estado IN ('pendiente', 'confirmada', 'cancelada', 'completada')),
  notas text,
  created_at timestamptz DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_citas_usuario_movil ON citas (usuario_movil_id);
CREATE INDEX IF NOT EXISTS idx_citas_institucion ON citas (institucion_id);
CREATE INDEX IF NOT EXISTS idx_citas_fecha ON citas (institucion_id, fecha_hora);

ALTER TABLE donaciones ADD COLUMN IF NOT EXISTS comprobante_path text;
ALTER TABLE usuarios_moviles ADD COLUMN IF NOT EXISTS fcm_token text;

-- Comprobación final: tabla creada y columnas agregadas.
SELECT COUNT(*) AS citas FROM citas;
SELECT column_name FROM information_schema.columns
  WHERE table_name IN ('donaciones', 'usuarios_moviles')
  AND column_name IN ('comprobante_path', 'fcm_token')
  ORDER BY table_name, column_name;
