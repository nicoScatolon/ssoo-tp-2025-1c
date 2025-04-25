package main

import (
	"log"
	"net/http"
	"strconv"

	"github.com/sisoputnfrba/tp-golang/memoria/globals"
	"github.com/sisoputnfrba/tp-golang/memoria/utils"
	"github.com/sisoputnfrba/tp-golang/utils/connectionUtils"
)

func main() {
	utils.ConfigurarLogger()

	globals.ClientConfig = &globals.Config{}
	err := connectionUtils.IniciarConfiguracion("config/configMemoria.json", globals.ClientConfig)

	if err != nil {
		log.Fatalf("No se pudo cargar la configuración: %s", err.Error())
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/mensaje", connectionUtils.RecibirMensaje)
	log.Printf("Memoria iniciado ")
	err = http.ListenAndServe(":"+strconv.Itoa(globals.ClientConfig.PortMemory), mux)

	if err != nil {
		log.Fatalf("Error al conectarse con el servidor")
	}

}
