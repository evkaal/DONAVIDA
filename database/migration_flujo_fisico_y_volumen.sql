BEGIN;

-- Volumen capturado por bolsa y fecha de alta en el almacén.
ALTER TABLE hemocomponentes
  ADD COLUMN IF NOT EXISTS volumen_ml integer NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS created_at timestamptz NOT NULL DEFAULT NOW();

-- Las filas heredadas sin volumen conservan un valor de referencia por
-- hemocomponente. El volumen explícito de cualquier bolsa se respeta.
UPDATE hemocomponentes h
SET volumen_ml = COALESCE(NULLIF(th.volumen_ml, 0), CASE
  WHEN LOWER(th.componente) LIKE '%sangre total%' THEN 450
  WHEN LOWER(th.componente) LIKE '%concentrado%' OR LOWER(th.componente) LIKE '%eritrocitario%' THEN 250
  WHEN LOWER(th.componente) LIKE '%plasma%' THEN 250
  WHEN LOWER(th.componente) LIKE '%plaqueta%' THEN 50
  ELSE 0
END)
FROM tipos_hemocomponente th
WHERE th.id = h.tipo_hemocomponente_id
  AND COALESCE(h.volumen_ml, 0) = 0;

ALTER TABLE hemocomponentes
  ALTER COLUMN volumen_ml SET DEFAULT 0,
  ALTER COLUMN volumen_ml SET NOT NULL;

-- Estas dos columnas históricas son timestamp without time zone. La BD local
-- opera en UTC y los valores existentes se escribieron como hora UTC; se
-- convierten preservando ese instante antes de presentarlo en México.
DO $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema() AND table_name = 'solicitudes_emergencia'
      AND column_name = 'fecha_solicitud' AND data_type = 'timestamp without time zone'
  ) THEN
    ALTER TABLE solicitudes_emergencia
      ALTER COLUMN fecha_solicitud TYPE timestamptz
      USING fecha_solicitud AT TIME ZONE 'UTC';
  END IF;
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema() AND table_name = 'solicitudes_emergencia'
      AND column_name = 'fecha_cierre' AND data_type = 'timestamp without time zone'
  ) THEN
    ALTER TABLE solicitudes_emergencia
      ALTER COLUMN fecha_cierre TYPE timestamptz
      USING fecha_cierre AT TIME ZONE 'UTC';
  END IF;
END $$;

ALTER TABLE solicitudes_emergencia
  ADD COLUMN IF NOT EXISTS institucion_receptora_id integer REFERENCES instituciones(id),
  ADD COLUMN IF NOT EXISTS fecha_recepcion timestamptz,
  ADD COLUMN IF NOT EXISTS usuario_recepcion_id integer REFERENCES usuarios(id);

INSERT INTO estados_solicitud (nombre)
VALUES ('en_envio'), ('recibida')
ON CONFLICT (nombre) DO NOTHING;

INSERT INTO estados_hemocomponente (nombre)
VALUES ('Reservada')
ON CONFLICT (nombre) DO NOTHING;

INSERT INTO estados_asignacion (nombre)
VALUES ('en_envio'), ('recibida')
ON CONFLICT (nombre) DO NOTHING;

INSERT INTO tipos_alerta (nombre, descripcion)
VALUES
  ('solicitud_en_envio', 'Solicitud aceptada y unidades reservadas para despacho'),
  ('solicitud_recibida', 'El solicitante confirmó la recepción física de las unidades'),
  ('solicitud_rechazada', 'Una solicitud de emergencia fue rechazada')
ON CONFLICT (nombre) DO NOTHING;

-- Trazabilidad explícita de cada entrada y salida derivada de una solicitud.
CREATE TABLE IF NOT EXISTS movimientos_inventario (
  id bigserial PRIMARY KEY,
  solicitud_id integer NOT NULL REFERENCES solicitudes_emergencia(id),
  hemocomponente_id integer NOT NULL REFERENCES hemocomponentes(id),
  institucion_id integer NOT NULL REFERENCES instituciones(id),
  tipo_movimiento varchar(30) NOT NULL,
  usuario_id integer REFERENCES usuarios(id),
  created_at timestamptz NOT NULL DEFAULT NOW(),
  UNIQUE (solicitud_id, hemocomponente_id, institucion_id, tipo_movimiento)
);

CREATE INDEX IF NOT EXISTS idx_hemocomponentes_created_at
  ON hemocomponentes (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_solicitudes_institucion_receptora
  ON solicitudes_emergencia (institucion_receptora_id, estado_id);

COMMIT;
