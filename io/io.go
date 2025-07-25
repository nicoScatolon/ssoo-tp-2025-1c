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

	globals.ClientConfig = &globals.Config{}
	err := utils.IniciarConfiguracion()
	if err != nil {
		log.Fatalf("No se pudo cargar la configuracion: %s", err)
	}

	//utils.RealizarHandshakeInicial()

	// Registrar la función para manejar la ruta "/solicitar-io"
	http.HandleFunc("/solicitar-io", utils.SolicitudEjecucionHandler)
	utils.ConfigurarLogger("io", globals.NombreIO, globals.ClientConfig.LogLevel)
	utils.IniciarServidor()

	//utils.IniciarServidor()
}
