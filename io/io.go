package main

import (
	"log"
	"net/http"
	"os"

	"github.com/sisoputnfrba/tp-golang/io/globals"
	"github.com/sisoputnfrba/tp-golang/io/utils"
	"github.com/sisoputnfrba/tp-golang/utils/connectionUtils"
)

func main() {
	utils.ConfigurarLogger()
	globals.ClientConfig = &globals.Config{}
	err := connectionUtils.IniciarConfiguracion("configsIO/config.json", globals.ClientConfig)
	if err != nil {
		log.Fatalf("No se pudo cargar la configuración: %s", err.Error())
	}
	puerto := globals.ClientConfig.PortIO
	
	// Verificar que se haya pasado el nombre de la interfaz IO como argumento
	if len(os.Args) < 2 {
		log.Fatalln("Debe indicar un nombre para la interfaz IO.")
	}
	nombreIO := os.Args[1]
	
	log.Println("IO iniciado")

	// Crear un nuevo mux (multiplexer HTTP) para manejar las rutas
	mux := http.NewServeMux()

	// Registrar la función para manejar la ruta "/mensaje"
	mux.HandleFunc("/mensaje", utils.RecibirMensaje)

	log.Printf("IO escuchando en puerto: %d", puerto)

	utils.LevantarServidorHTTP(puerto, mux)

	utils.RealizarHandshake(nombreIO)
}