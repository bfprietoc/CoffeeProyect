-- 014: archivar cafés sin borrarlos. Un café archivado desaparece del
-- catálogo público (home, /coffees, ficha) pero conserva su historial de
-- órdenes; el panel admin puede verlo, archivado y desarchivar.
ALTER TABLE coffees ADD COLUMN archived BOOLEAN NOT NULL DEFAULT false;