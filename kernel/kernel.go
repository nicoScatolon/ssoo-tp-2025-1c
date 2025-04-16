package main

import (
	// "log"
	// "net/http"
	// "strconv"

	// "github.com/sisoputnfrba/tp-golang/kernel/globals"
	"github.com/sisoputnfrba/tp-golang/kernel/utils"
	// "github.com/sisoputnfrba/tp-golang/utils/conexiones"
)

func main() {
	// utils.ConfigurarLogger()

	// globals.ClientConfig = &globals.Config{}
	// err := connectionUtils.IniciarConfiguracion("configKernel/config.json", globals.ClientConfig)

	// if err != nil {
	// 	log.Fatalf("No se pudo cargar la configuración: %s", err.Error())
	// }

	// mux := http.NewServeMux()
	// mux.HandleFunc("/mensaje", connectionUtils.RecibirMensaje)
	// log.Printf("Kernel iniciado ")
	// err = http.ListenAndServe(":"+strconv.Itoa(globals.ClientConfig.PortKernel), mux)

	// if err != nil {
	// 	log.Fatalf("Error al conectarse con el servidor")
	// }
	utils.IniciarServidor()

}
