package main

import (
	"log"
	"net/http"
	"strconv"
	
	"github.com/sisoputnfrba/tp-golang/io/globals"
	"github.com/sisoputnfrba/tp-golang/io/utils"
)

func main() {
	utils.ConfigurarLogger()
	
	globals.ClientConfig = utils.IniciarConfiguracion("configsIO/config.json")

	if globals.ClientConfig == nil {
		log.Fatalf("No se puede cargar la configuración")
	}
	
	
	log.Println("IO iniciado")

	mux := http.NewServeMux()
	mux.HandleFunc("/mensaje", utils.RecibirMensaje)
	log.Printf("Kernel escuchando en puerto: %d", globals.ClientConfig.PortKernel)
	http.ListenAndServe(":"+strconv.Itoa(globals.ClientConfig.PortKernel), mux)
	
	log.Println("Enviando Mensaje al Kernel...")
	utils.InicializarConexion()
}