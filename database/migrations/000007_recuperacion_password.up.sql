-- Migración 000007: recuperación de contraseña (web y móvil).
--
-- Tabla `recuperacion_password`: códigos de 6 dígitos para restablecer
-- la contraseña. Se guarda SOLO el hash bcrypt del código (nunca el
-- código en claro). Un código expira en 1 hora y solo se puede usar una
-- vez. El `tipo` dice en qué tabla vive la cuenta: 'movil' ->
-- `usuarios_moviles`, 'web' -> `usuarios`. Al pedir un código nuevo, los
-- códigos previos de ese correo se marcan como usados.
--
-- Aplicar a mano en la VPS ANTES de reiniciar el backend con el código
-- nuevo (el backend NO corre migraciones al arrancar):
--   sudo -u postgres psql -d donavida -f database/migrations/000007_recuperacion_password.up.sql

CREATE TABLE IF NOT EXISTS recuperacion_password (
  id serial PRIMARY KEY,
  email varchar(150) NOT NULL,
  codigo_hash varchar(255) NOT NULL,
  tipo varchar(10) NOT NULL CHECK (tipo IN ('movil', 'web')),
  expira_at timestamptz NOT NULL,
  usado boolean DEFAULT false,
  created_at timestamptz DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_recuperacion_email ON recuperacion_password (email);
CREATE INDEX IF NOT EXISTS idx_recuperacion_vigente ON recuperacion_password (email, usado, expira_at);

-- Comprobación final: tabla creada.
SELECT COUNT(*) AS recuperacion_password FROM recuperacion_password;
