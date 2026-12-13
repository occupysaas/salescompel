# Probe records. Contact hosts the probe fields (custom objects are blocked by the edition).
ACCOUNTS = {
    'A1': {'Name': 'SC Probe Acct One', 'Acct_Num__c': 5},
    'A2': {'Name': 'SC Probe Acct Two', 'Acct_Num__c': None},
}
RECORDS = {
    'typ':   {'Num__c': 12.5, 'Cur__c': 100.25, 'Pct__c': 12.5, 'Text__c': 'Hello World',
              'Date__c': '2024-02-29', 'DateTime__c': '2024-03-10T10:30:00Z', 'Check__c': True,
              'Pick__c': 'B', 'acct': 'A1'},
    'null':  {'Num__c': None, 'Cur__c': None, 'Pct__c': None, 'Text__c': None, 'Date__c': None,
              'DateTime__c': None, 'Check__c': False, 'Pick__c': None, 'acct': None},
    'zero':  {'Num__c': 0, 'Cur__c': 0, 'Pct__c': 0, 'Text__c': '', 'Date__c': '2024-01-31',
              'DateTime__c': '2024-01-01T07:59:59Z', 'Check__c': False, 'Pick__c': 'A', 'acct': 'A2'},
    'neg':   {'Num__c': -7.25, 'Cur__c': -3.5, 'Pct__c': -50, 'Text__c': '  padded  ',
              'Date__c': '2023-12-31', 'DateTime__c': '2024-11-03T08:30:00Z', 'Check__c': True,
              'Pick__c': 'C', 'acct': 'A1'},
    'uni':   {'Num__c': 0.3333, 'Cur__c': 0.33, 'Pct__c': 33.33, 'Text__c': 'é日本😀',
              'Date__c': '2023-03-01', 'DateTime__c': '2024-02-29T08:00:00Z', 'Check__c': False,
              'Pick__c': None, 'acct': None},
    'big':   {'Num__c': 123456789.1234, 'Cur__c': 99999.99, 'Pct__c': 100, 'Text__c': '42.50',
              'Date__c': '2024-12-31', 'DateTime__c': '2024-12-31T23:30:00Z', 'Check__c': True,
              'Pick__c': 'A', 'acct': 'A2'},
    'mixed': {'Num__c': 2.5, 'Cur__c': -2.5, 'Pct__c': 0.5, 'Text__c': 'MiXeD café ß',
              'Date__c': '2024-03-31', 'DateTime__c': '2024-03-10T09:59:59Z', 'Check__c': False,
              'Pick__c': 'C', 'acct': 'A1'},
}
