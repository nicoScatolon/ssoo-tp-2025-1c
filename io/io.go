package main

import (
	"log"
	"net/http"
	"os"

	"github.com/sisoputnfrba/tp-golang/io/globals"
	"github.com/sisoputnfrba/tp-golang/io/utils"
)

func main() {
	// Verificar que se haya pasado el nombre de la interfaz IO como argumento
	if len(os.Args) < 2 {
		log.Fatalln("Debe indicar un nombre para la interfaz IO.")
	}
	globals.NombreIO = os.Args[1]

	// Registrar la función para manejar la ruta "/solicitar-io"
	http.HandleFunc("/solicitar-io", utils.SolicitudEjecucionHandler)
	
	utils.IniciarServidor()

	utils.RealizarHandshakeInicial()
}