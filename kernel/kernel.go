package main

import (
	"log"
	"net/http"
	"strconv"

	"github.com/sisoputnfrba/tp-golang/kernel/globals"
	"github.com/sisoputnfrba/tp-golang/kernel/utils"
)

func main() {
	utils.ConfigurarLogger()
	globals.ClienteConfig = utils.IniciarConfiguracion("configKernel/config.json")

	if globals.ClienteConfig == nil {
		log.Fatalf("Error a cargar la configuracion")
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/mensaje", utils.RecibirMensaje)
	log.Printf("Kernel iniciado ")
	err := http.ListenAndServe(":"+strconv.Itoa(globals.ClienteConfig.PortKernel), mux)

	if err != nil {
		log.Fatalf("Error al conectarse con el servidor")
	}
	
}
