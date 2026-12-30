package outbound

import (
	"bytes"
	"errors"
	"slices"
	"strconv"
)

const (
	wsdlNS       = "http://schemas.xmlsoap.org/wsdl/"
	wsdlSOAPNS   = "http://schemas.xmlsoap.org/wsdl/soap/"
	httpNS       = "http://schemas.xmlsoap.org/soap/http"
	enterpriseNS = "urn:enterprise.soap.sforce.com"
)

// WSDL describes the service that a message's endpoint has to offer: one
// operation, which takes what Envelope writes and answers what ReadAck reads.
// The object's type holds only the message's own fields. Each prefix is
// declared once, on the root.
func WSDL(object string, columns []Column, endpoint string) ([]byte, error) {
	if !xmlName.MatchString(object) || slices.ContainsFunc(columns, func(c Column) bool { return !xmlName.MatchString(c.Name) }) {
		return nil, errors.New("the object or a field has a name that XML does not allow")
	}
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<definitions xmlns="` + wsdlNS + `" xmlns:soap="` + wsdlSOAPNS + `" xmlns:xsd="` + schemaNS + `"
  xmlns:ent="` + enterpriseNS + `" xmlns:ens="` + objectNS + `" xmlns:tns="` + outboundNS + `"
  targetNamespace="` + outboundNS + `">
  <types>
    <xsd:schema elementFormDefault="qualified" targetNamespace="` + enterpriseNS + `">
      <xsd:simpleType name="ID">
        <xsd:restriction base="xsd:string">
          <xsd:pattern value="[a-zA-Z0-9]{18}"/>
        </xsd:restriction>
      </xsd:simpleType>
    </xsd:schema>
    <xsd:schema elementFormDefault="qualified" targetNamespace="` + objectNS + `">
      <xsd:import namespace="` + enterpriseNS + `"/>
      <xsd:complexType name="sObject">
        <xsd:sequence>
          <xsd:element name="Id" type="ent:ID"/>
        </xsd:sequence>
      </xsd:complexType>
      <xsd:complexType name="` + object + `">
        <xsd:complexContent>
          <xsd:extension base="ens:sObject">
            <xsd:sequence>
`)
	for _, c := range columns {
		typ := "xsd:" + c.Type
		if c.Type == "ID" {
			typ = "ent:ID"
		}
		b.WriteString(`              <xsd:element name="` + c.Name + `" type="` + typ + `" minOccurs="0"/>` + "\n")
	}
	b.WriteString(`            </xsd:sequence>
          </xsd:extension>
        </xsd:complexContent>
      </xsd:complexType>
    </xsd:schema>
    <xsd:schema elementFormDefault="qualified" targetNamespace="` + outboundNS + `">
      <xsd:import namespace="` + enterpriseNS + `"/>
      <xsd:import namespace="` + objectNS + `"/>
      <xsd:element name="notifications">
        <xsd:complexType>
          <xsd:sequence>
            <xsd:element name="OrganizationId" type="ent:ID"/>
            <xsd:element name="ActionId" type="ent:ID"/>
            <xsd:element name="SessionId" type="xsd:string" nillable="true"/>
            <xsd:element name="EnterpriseUrl" type="xsd:string"/>
            <xsd:element name="PartnerUrl" type="xsd:string"/>
            <xsd:element name="Notification" type="tns:` + object + `Notification" maxOccurs="` + strconv.Itoa(MaxNotifications) + `"/>
          </xsd:sequence>
        </xsd:complexType>
      </xsd:element>
      <xsd:complexType name="` + object + `Notification">
        <xsd:sequence>
          <xsd:element name="Id" type="ent:ID"/>
          <xsd:element name="sObject" type="ens:` + object + `"/>
        </xsd:sequence>
      </xsd:complexType>
      <xsd:element name="notificationsResponse">
        <xsd:complexType>
          <xsd:sequence>
            <xsd:element name="Ack" type="xsd:boolean"/>
          </xsd:sequence>
        </xsd:complexType>
      </xsd:element>
    </xsd:schema>
  </types>
  <message name="notificationsRequest">
    <part name="request" element="tns:notifications"/>
  </message>
  <message name="notificationsResponse">
    <part name="response" element="tns:notificationsResponse"/>
  </message>
  <portType name="NotificationPort">
    <operation name="notifications">
      <input message="tns:notificationsRequest"/>
      <output message="tns:notificationsResponse"/>
    </operation>
  </portType>
  <binding name="NotificationBinding" type="tns:NotificationPort">
    <soap:binding style="document" transport="` + httpNS + `"/>
    <operation name="notifications">
      <soap:operation soapAction=""/>
      <input><soap:body use="literal"/></input>
      <output><soap:body use="literal"/></output>
    </operation>
  </binding>
  <service name="NotificationService">
    <port name="Notification" binding="tns:NotificationBinding">
      <soap:address location="`)
	escape(&b, endpoint)
	b.WriteString(`"/>
    </port>
  </service>
</definitions>
`)
	return b.Bytes(), nil
}
