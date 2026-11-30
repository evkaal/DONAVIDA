-- Revierte la migración 000008 (citas, comprobante y token FCM).
--
-- OJO: borra la tabla `citas` con TODAS sus citas y quita las columnas
-- `comprobante_path` (los archivos subidos quedan huérfanos en el disco,
-- hay que borrarlos a mano de UPLOADS_DIR) y `fcm_token` (los donantes
-- tendrían que volver a registrar su token al abrir la app).
--   sudo -u postgres psql -d donavida -f 000008_citas_comprobante.down.sql

DROP TABLE IF EXISTS citas;

ALTER TABLE donaciones DROP COLUMN IF EXISTS comprobante_path;
ALTER TABLE usuarios_moviles DROP COLUMN IF EXISTS fcm_token;
