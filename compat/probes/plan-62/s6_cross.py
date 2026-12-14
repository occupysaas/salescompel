# Cross-object reads and a blank lookup (spec Review Focus 2).
import common as c

C = "Contact"
acct = c.create("Account", {"Name": "P62 Bank", "Industry": "Banking"})
x = c.rule("Bank_Contacts", 'ISPICKVAL(Account.Industry, "Banking")', "No contacts at banks.", "AccountId")
y = c.rule("Account_Name_Blank", "ISBLANK(Account.Name)", "Account name is blank (top).")
c.deploy_ok(C, [x, y])
v = c.rule_view([x, y])
c.case("crossobject-parent-field", C, v, "POST", c.sobj(C),
       {"LastName": "P62 Bank Contact", "AccountId": acct})
c.case("blank-lookup", C, v, "POST", c.sobj(C), {"LastName": "P62 No Account"},
       note="no AccountId: parent fields read blank")
c.destroy_rules(C, [x, y])
c.delete("Account", acct)
