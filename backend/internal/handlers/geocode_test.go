package handlers

import "testing"

// Pruebas en vivo contra Nominatim (necesitan internet). No son para CI
// sin red: son para verificar a mano que la geocodificación responde y
// que el cuadro de Oaxaca descarta puntos de otra ciudad.
func TestGeocodificarDireccion(t *testing.T) {
	lat, lon, ok := geocodificarDireccion("Los Libres 406, Centro, Oaxaca de Juárez, Oaxaca, 68000, México")
	if !ok {
		t.Fatal("Nominatim no devolvió coordenadas para la dirección de Banco de Sangre Ángeles")
	}
	if lat < 17.05 || lat > 17.08 || lon < -96.73 || lon > -96.71 {
		t.Fatalf("coordenadas fuera de lo esperado para Ángeles: %f, %f", lat, lon)
	}
	t.Logf("Ángeles -> %f, %f", lat, lon)
}

func TestGeocodificarInstitucionBANSIV(t *testing.T) {
	// BANSIV no está en Nominatim ni por dirección ni por nombre: debe
	// caer al último recurso (la colonia Cinco Señores), a ~200 m del real.
	lat, lon, ok := geocodificarInstitucion("Banco de Sangre Integral del Valle", "21 de Marzo 204", "Cinco Señores", "68120")
	if !ok {
		t.Fatal("ni la colonia Cinco Señores geocodificó")
	}
	if lat < 17.04 || lat > 17.07 || lon < -96.72 || lon > -96.70 {
		t.Fatalf("coordenadas fuera de Cinco Señores: %f, %f", lat, lon)
	}
	t.Logf("BANSIV (por colonia) -> %f, %f", lat, lon)
}

func TestGeocodificarInstitucion(t *testing.T) {
	lat, lon, ok := geocodificarInstitucion("Banco de Sangre Ángeles", "Los Libres 406-A", "Centro", "68000")
	if !ok {
		t.Fatal("no se geocodificó Banco de Sangre Ángeles")
	}
	if lat < 17.05 || lat > 17.08 || lon < -96.73 || lon > -96.71 {
		t.Fatalf("coordenadas fuera de lo esperado para Ángeles: %f, %f", lat, lon)
	}
	t.Logf("Ángeles -> %f, %f", lat, lon)
}

func TestGeocodificarDireccionVaga(t *testing.T) {
	// Una dirección inventada no debe devolver coordenadas.
	if _, _, ok := geocodificarDireccion("calle inexistente xyz 123, Oaxaca de Juárez, Oaxaca, México"); ok {
		t.Fatal("una dirección inventada no debería geocodificar")
	}
	// Y una calle real de otra ciudad tampoco (el cuadro de Oaxaca la descarta).
	if _, _, ok := geocodificarDireccion("Reforma 222, Ciudad de México, México"); ok {
		t.Fatal("una dirección de CDMX no debería pasar el cuadro de Oaxaca")
	}
}
