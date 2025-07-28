package main

import (
	"log"
	"net/http"
	"os"
	"strconv"

	"github.com/sisoputnfrba/tp-golang/io/globals"
	"github.com/sisoputnfrba/tp-golang/io/utils"
)

func main() {
	// Verificar que se haya pasado el nombre de la interfaz IO como argumento
	if len(os.Args) < 2 {
		log.Fatalln("Debe indicar un nombre para la interfaz IO.")
	}
	globals.NombreIO = os.Args[1]

	var puertoStr string
	var puerto int
	var err error

	// Verificar si se paso el segundo argumento (puerto) o usar valor por defecto
	if len(os.Args) > 2 {
		puertoStr = os.Args[2]
	}

	err = utils.IniciarConfiguracion()
	if err != nil {
		log.Fatalf("No se pudo cargar la configuracion: %s", err)
	}

	if puertoStr != "" {
		puerto, err = strconv.Atoi(puertoStr)
		if err != nil {
			log.Fatalf("El puerto debe ser un numero entero valido. Valor recibido: %s", puertoStr)
		}
		if puerto < 1024 || puerto > 65535 {
			log.Fatalf("Puerto fuera de rango permitido (1024 - 65535). Valor recibido: %d", puerto)
		}
		globals.ClientConfig.PortIO = puerto
	} else {
		log.Println("Advertencia: No se envio segundo parametro, se usara el puerto por defecto.")
		puerto = globals.ClientConfig.PortIO
	}

	//utils.RealizarHandshakeInicial()

	// Registrar la funcion para manejar la ruta "/solicitar-io"
	http.HandleFunc("/solicitar-io", utils.SolicitudEjecucionHandler)
	utils.ConfigurarLogger("io", globals.NombreIO, globals.ClientConfig.LogLevel)
	utils.IniciarServidor()
}
